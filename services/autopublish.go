package services

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/repositories"
	"9itchi-job-api/utils"
)

const (
	// autoPublishRun bounds one backlog run.
	autoPublishRun = 30 * time.Minute
	// maxBacklogBooks and maxBacklogOffers bound what one run looks at.
	maxBacklogBooks  = 500
	maxBacklogOffers = 2000
	// maxAutoRetries is how many failed books one run reads again, one after the other (readings share 2 slots).
	maxAutoRetries = 2
)

// BookAutoPublisher publishes a read book's complete topics and reads a failed book again (BookAdminService).
type BookAutoPublisher interface {
	AutoPublish(ctx context.Context, id string) (topics int, bookPublished bool, err error)
	RetryAuto(ctx context.Context, id string, started func()) *models.ApiError
}

// AutoPublishService is the backlog run: what waits for an admin and can go online by itself does. Draft books and
// the pending topics of published books are published as after a reading, each failed book is read again once, and
// pending collected offers are published when complete (else they get their note).
type AutoPublishService interface {
	// POST /admin/books/auto-publish and /internal/books/auto-publish: start a run in the background; false when one
	// already runs (here or on another instance)
	Start(ctx context.Context) (*api.AutoPublishStarted, *models.ApiError)
	// GET /admin/books/auto-publish: how the last run of this instance went
	Progress() api.AutoPublishProgress
}

type autoPublishService struct {
	repo  repositories.AutoPublishRepository
	books BookAutoPublisher
	now   func() time.Time
	// background runs work after the request returns (tests run it inline).
	background func(func(ctx context.Context))
	// running is true while a run goes on in this instance; the advisory lock keeps other instances apart.
	running  atomic.Bool
	mu       sync.Mutex
	progress api.AutoPublishProgress
}

func NewAutoPublishService(repo repositories.AutoPublishRepository, books BookAutoPublisher) AutoPublishService {
	return &autoPublishService{repo: repo, books: books, now: time.Now,
		background: func(fn func(ctx context.Context)) { go fn(context.Background()) }}
}

func (s *autoPublishService) Progress() api.AutoPublishProgress {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.progress
}

// update changes the progress under the lock.
func (s *autoPublishService) update(fn func(p *api.AutoPublishProgress)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.progress)
}

func (s *autoPublishService) Start(ctx context.Context) (*api.AutoPublishStarted, *models.ApiError) {
	if !s.running.CompareAndSwap(false, true) {
		return &api.AutoPublishStarted{Started: false}, nil
	}
	unlock, ok, err := s.repo.TryLock(ctx)
	if err != nil {
		s.running.Store(false)
		return nil, internalError("auto-publish lock", err)
	}
	if !ok {
		s.running.Store(false)
		return &api.AutoPublishStarted{Started: false}, nil
	}
	started := s.now().UTC()
	s.update(func(p *api.AutoPublishProgress) { *p = api.AutoPublishProgress{Running: true, StartedAt: &started} })
	s.background(func(bg context.Context) {
		defer s.running.Store(false)
		defer unlock()
		ctx, cancel := context.WithTimeout(bg, autoPublishRun)
		defer cancel()
		s.run(ctx)
		// The count is read with a fresh context: the run's may be spent.
		rec, done := context.WithTimeout(context.Background(), 10*time.Second)
		left, err := s.repo.CountPendingTopics(rec)
		done()
		finished := s.now().UTC()
		s.update(func(p *api.AutoPublishProgress) {
			p.Running, p.FinishedAt = false, &finished
			if err != nil {
				p.Errors++
			} else {
				p.TopicsLeft = left
			}
		})
		p := s.Progress()
		utils.Logger.Logger.Infow("auto-publish run", "books_published", p.BooksPublished, "topics_published", p.TopicsPublished,
			"topics_left", p.TopicsLeft, "offers_published", p.OffersPublished, "retried", p.Retried, "errors", p.Errors)
	})
	return &api.AutoPublishStarted{Started: true}, nil
}

func (s *autoPublishService) failed(what string, err error) {
	utils.Logger.Logger.Warnw("auto-publish run: "+what, "error", err)
	s.update(func(p *api.AutoPublishProgress) { p.Errors++ })
}

// run goes through the backlog in order: draft books, published books with pending topics, failed books, offers.
func (s *autoPublishService) run(ctx context.Context) {
	for _, list := range []func(context.Context, int) ([]string, error){s.repo.DraftBooks, s.repo.PublishedWithPending} {
		ids, err := list(ctx, maxBacklogBooks)
		if err != nil {
			s.failed("list books", err)
			continue
		}
		for _, id := range ids {
			if ctx.Err() != nil {
				return
			}
			n, published, err := s.books.AutoPublish(ctx, id)
			s.update(func(p *api.AutoPublishProgress) {
				p.TopicsPublished += n
				if published {
					p.BooksPublished++
				}
			})
			if err != nil {
				s.failed("publish book "+id, err)
			}
		}
	}
	s.retryFailed(ctx)
	s.publishOffers(ctx)
}

// retryFailed reads again up to maxAutoRetries failed books, one after the other, each once ever: a book is marked
// when its reading starts (a reading still waiting for a slot when the run ends is tried again next run), or when it
// can never be read again (no PDF, unreadable). A book read as a draft is published as after any reading.
func (s *autoPublishService) retryFailed(ctx context.Context) {
	ids, err := s.repo.FailedBooks(ctx, maxAutoRetries)
	if err != nil {
		s.failed("list failed books", err)
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		started := false
		apiErr := s.books.RetryAuto(ctx, id, func() {
			started = true
			s.markRetried(ctx, id)
		})
		switch {
		case apiErr == nil && started:
			s.update(func(p *api.AutoPublishProgress) { p.Retried++ })
		case apiErr == nil:
			// It never got a slot: tried again next run.
		case apiErr.Code == http.StatusConflict:
			// Another reading took it meanwhile.
		case apiErr.Code < http.StatusInternalServerError:
			s.markRetried(ctx, id)
			s.failed("retry book "+id, apiErr.Error)
		default:
			s.failed("retry book "+id, apiErr.Error)
		}
	}
}

func (s *autoPublishService) markRetried(ctx context.Context, id string) {
	rec, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer done()
	if _, err := s.repo.MarkRetried(rec, id); err != nil {
		s.failed("mark retried "+id, err)
	}
}

// today is the current day in Tunis, as the date the closing dates are compared with.
func (s *autoPublishService) today() time.Time {
	y, m, d := s.now().In(tunis).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// publishOffers publishes the complete pending collected offers; the others get the note saying what they lack.
func (s *autoPublishService) publishOffers(ctx context.Context) {
	offers, err := s.repo.PendingOffers(ctx, maxBacklogOffers, s.today())
	if err != nil {
		s.failed("list offers", err)
		return
	}
	for _, j := range offers {
		if ctx.Err() != nil {
			return
		}
		if j == nil {
			continue
		}
		if note := publishable(j); note != "" {
			if j.ReviewNote == nil || *j.ReviewNote != note {
				if err := s.repo.SetNote(ctx, j.ID, note); err != nil {
					s.failed("note offer "+j.ID, err)
				}
			}
			continue
		}
		// Only an offer still pending: one an admin hid or published meanwhile is left as it is.
		ok, err := s.repo.PublishPending(ctx, j.ID)
		if err != nil {
			s.failed("publish offer "+j.ID, err)
			continue
		}
		if ok {
			s.update(func(p *api.AutoPublishProgress) { p.OffersPublished++ })
		}
	}
}
