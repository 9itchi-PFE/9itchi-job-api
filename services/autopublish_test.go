package services

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"9itchi-job-api/internal/testpdf"
	"9itchi-job-api/models"
	"9itchi-job-api/models/db"
	"9itchi-job-api/pkg/ai"
	"9itchi-job-api/services/mocks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	topicA = "00000000-0000-4000-8000-00000000000a"
	topicB = "00000000-0000-4000-8000-00000000000b"
	topicC = "00000000-0000-4000-8000-00000000000c"
)

var subject = strings.Repeat("Tu conçois un module de synchronisation. ", 3)

// autoEnv is a book read by the AI: topic A is complete but lacks location, start and skills; B is complete with
// everything; C has a description too short to publish.
type autoEnv struct {
	*bookEnv
	auto        *mocks.AutoPublishRepository
	offers      *fakeExtractor
	status      string
	importError string
	day         time.Time
}

func newAutoEnv(status string) *autoEnv {
	e := &autoEnv{bookEnv: newBookEnv(), auto: &mocks.AutoPublishRepository{}, offers: &fakeExtractor{offers: map[string]*ai.Offer{
		"Synchronisation hors ligne": {IsPFE: true, Skills: []string{"Kotlin", " ", "kotlin", "Room"}},
	}}, status: status}
	e.svc.auto, e.svc.offers = e.auto, e.offers
	city := "Sfax"
	e.books.GetByIDFn = func(context.Context, string) (*db.Book, error) {
		return &db.Book{ID: bookID, Company: "Novapay", City: &city, Status: e.status, ImportError: e.importError}, nil
	}
	mode, start := "on_site", time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	e.books.TopicsFn = func(context.Context, string, int) ([]*db.BookTopic, error) {
		return []*db.BookTopic{
			{ID: topicA, ReviewStatus: db.ReviewPending},
			{ID: topicB, ReviewStatus: db.ReviewPending, StartsOn: &start, WorkMode: &mode},
			{ID: topicC, ReviewStatus: db.ReviewPending, StartsOn: &start, WorkMode: &mode},
		}, nil
	}
	own := "Tunis"
	e.auto.PendingTopicsFn = func(context.Context, string, int) ([]*db.Job, error) {
		return []*db.Job{
			{ID: topicA, Title: "Synchronisation hors ligne", Company: "Novapay", Description: subject},
			{ID: topicB, Title: "Détection de fraude", Company: "Novapay", Location: own, Description: subject, StartsOn: &start, WorkMode: &mode,
				DurationMonths: intp(6), Skills: []string{"Python"}},
			{ID: topicC, Title: "Tableau de bord", Company: "Novapay", Description: "Un tableau."},
		}, nil
	}
	e.auto.PublishBookFn = func(_ context.Context, _ string, ids []string, day time.Time) (int, error) {
		e.status, e.day = db.BookPublished, day
		return len(ids), nil
	}
	return e
}

func TestAutoPublishBook(t *testing.T) {
	ctx := context.Background()

	t.Run("a draft book is published with its complete topics, the others keep a note", func(t *testing.T) {
		e := newAutoEnv(db.BookDraft)
		n, published, err := e.svc.AutoPublish(ctx, bookID)
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		assert.True(t, published)
		assert.Equal(t, []string{topicA, topicB}, e.auto.Published)
		assert.Equal(t, fixedNow.Truncate(24*time.Hour), e.day)
		assert.Equal(t, map[string]string{topicC: NoteShortDetail}, e.auto.Notes)

		require.Contains(t, e.auto.Fills, topicA)
		fill := e.auto.Fills[topicA]
		assert.Equal(t, "Sfax", fill.Location, "no shared location: the book's city")
		assert.Equal(t, "2027-02-01", fill.StartsOn.Format("2006-01-02"), "B and C agree on the start")
		assert.Equal(t, "on_site", fill.WorkMode)
		assert.Nil(t, fill.DurationMonths, "only B says a duration: not shared")
		assert.Equal(t, []string{"Kotlin", "Room"}, fill.Skills, "skills read by ai-api from the title and description")
		assert.NotContains(t, e.auto.Fills, topicB, "a topic with everything is left as it is")
		require.Len(t, e.offers.calls, 1, "only the topic without skills is sent to ai-api")
		assert.Contains(t, e.offers.calls[0].Text, "Synchronisation hors ligne\n\n")
	})

	t.Run("topics an admin hid during the run are not published, and not counted", func(t *testing.T) {
		e := newAutoEnv(db.BookDraft)
		e.auto.PublishBookFn = func(context.Context, string, []string, time.Time) (int, error) { return 1, nil }
		n, published, err := e.svc.AutoPublish(ctx, bookID)
		require.NoError(t, err)
		assert.Equal(t, 1, n, "the guarded update published one of the two")
		assert.True(t, published)

		e.auto.PublishBookFn = func(context.Context, string, []string, time.Time) (int, error) { return 0, nil }
		n, published, err = e.svc.AutoPublish(ctx, bookID)
		require.NoError(t, err)
		assert.Zero(t, n)
		assert.False(t, published, "every topic was hidden: the book is not published")
	})

	t.Run("no topic publishable: the book stays draft", func(t *testing.T) {
		e := newAutoEnv(db.BookDraft)
		e.auto.PendingTopicsFn = func(context.Context, string, int) ([]*db.Job, error) {
			return []*db.Job{{ID: topicC, Title: "Tableau de bord", Company: "Novapay", Description: "Un tableau."}}, nil
		}
		n, published, err := e.svc.AutoPublish(ctx, bookID)
		require.NoError(t, err)
		assert.Zero(t, n)
		assert.False(t, published)
		assert.Empty(t, e.auto.Published, "nothing is published")
		assert.Equal(t, db.BookDraft, e.status)
	})

	t.Run("a book read in part stays draft, its topics noted for an admin", func(t *testing.T) {
		e := newAutoEnv(db.BookDraft)
		e.importError = db.BookErrPartial
		n, published, err := e.svc.AutoPublish(ctx, bookID)
		require.NoError(t, err)
		assert.Zero(t, n)
		assert.False(t, published)
		assert.Empty(t, e.auto.Published)
		assert.Empty(t, e.auto.Fills)
		assert.Empty(t, e.offers.calls)
		assert.Equal(t, map[string]string{topicA: NotePartialBook, topicB: NotePartialBook, topicC: NotePartialBook}, e.auto.Notes)
		assert.Equal(t, db.BookDraft, e.status)
	})

	t.Run("a note already given is not written again", func(t *testing.T) {
		e := newAutoEnv(db.BookDraft)
		note := NoteShortDetail
		e.auto.PendingTopicsFn = func(context.Context, string, int) ([]*db.Job, error) {
			return []*db.Job{{ID: topicC, Title: "T", Company: "C", Description: "court", ReviewNote: &note}}, nil
		}
		_, _, err := e.svc.AutoPublish(ctx, bookID)
		require.NoError(t, err)
		assert.Empty(t, e.auto.Notes)
	})

	t.Run("ai-api down: published without skills, asked once", func(t *testing.T) {
		e := newAutoEnv(db.BookDraft)
		e.offers.err = ai.ErrUnavailable
		e.auto.PendingTopicsFn = func(context.Context, string, int) ([]*db.Job, error) {
			return []*db.Job{
				{ID: topicA, Title: "A", Company: "Novapay", Description: subject},
				{ID: topicB, Title: "B", Company: "Novapay", Description: subject},
			}, nil
		}
		n, published, err := e.svc.AutoPublish(ctx, bookID)
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		assert.True(t, published)
		assert.Len(t, e.offers.calls, 1, "ai-api is not asked again for the next topics")
		assert.Empty(t, e.auto.Fills[topicA].Skills)
		assert.Equal(t, "Sfax", e.auto.Fills[topicA].Location, "the other fields are still filled")
	})

	t.Run("a published book: its pending topics one by one, those still pending only", func(t *testing.T) {
		e := newAutoEnv(db.BookPublished)
		e.auto.PublishPendingFn = func(_ context.Context, id string) (bool, error) { return id != topicB, nil }
		n, published, err := e.svc.AutoPublish(ctx, bookID)
		require.NoError(t, err)
		assert.Equal(t, 1, n, "B was hidden meanwhile: not counted")
		assert.False(t, published, "the book was already published")
		assert.Equal(t, []string{topicA, topicB}, e.auto.Published)
	})

	t.Run("a book being read, failed, or no repository: nothing", func(t *testing.T) {
		for _, st := range []string{db.BookImporting, db.BookFailed} {
			e := newAutoEnv(st)
			n, published, err := e.svc.AutoPublish(ctx, bookID)
			require.NoError(t, err)
			assert.Zero(t, n)
			assert.False(t, published)
			assert.Empty(t, e.auto.Notes)
		}
		e := newAutoEnv(db.BookDraft)
		e.svc.auto = nil
		n, _, err := e.svc.AutoPublish(ctx, bookID)
		assert.NoError(t, err)
		assert.Zero(t, n)
	})

	t.Run("a storage error is returned", func(t *testing.T) {
		e := newAutoEnv(db.BookDraft)
		e.auto.FillErr = errors.New("down")
		_, _, err := e.svc.AutoPublish(ctx, bookID)
		assert.Error(t, err)
		assert.Empty(t, e.auto.Published)
	})
}

var bookPDF = testpdf.Build("PFE Book 2027\nNovapay Systems", "Sujet NP-01\nSynchronisation hors ligne", "Sujet NP-02")

func TestBookReadIsPublishedAutomatically(t *testing.T) {
	e := newAutoEnv(db.BookDraft)
	e.svc.slots, e.svc.queueWait = make(chan struct{}, 1), time.Minute
	var slotsHeld []int
	e.offers.hook = func() { slotsHeld = append(slotsHeld, len(e.svc.slots)) }
	_, apiErr := e.svc.Import(context.Background(), bookAdmin, "novapay.pdf", bookPDF, "")
	require.Nil(t, apiErr)
	assert.Equal(t, db.BookDraft, e.books.Finished[0])
	assert.Equal(t, []string{topicA, topicB}, e.auto.Published, "the reading ended as a draft: published with its complete topics")
	assert.Equal(t, NoteShortDetail, e.auto.Notes[topicC])
	assert.Equal(t, []int{0}, slotsHeld, "the reading slot is given back before ai-api is asked for skills")

	e = newAutoEnv(db.BookDraft)
	e.ai.reply = func(int, ai.BookRequest) (*ai.Book, error) { return nil, ai.ErrUnavailable }
	_, apiErr = e.svc.Import(context.Background(), bookAdmin, "novapay.pdf", bookPDF, "")
	require.Nil(t, apiErr)
	assert.Equal(t, db.BookFailed, e.books.Finished[0])
	assert.Empty(t, e.auto.Published, "a failed reading publishes nothing")
}

func TestRetryAuto(t *testing.T) {
	ctx := context.Background()
	e := newAutoEnv(db.BookFailed)
	e.books.GetFileFn = func(context.Context, string) (*db.BookFile, error) {
		return &db.BookFile{BookID: bookID, Filename: "novapay.pdf", Data: bookPDF}, nil
	}
	e.books.ClaimRetryFn = func(context.Context, string, time.Time) (bool, error) { e.status = db.BookDraft; return true, nil }
	e.svc.background = func(func(context.Context)) { t.Fatal("the backlog's retry is not run in the background") }
	started := 0
	require.Nil(t, e.svc.RetryAuto(ctx, bookID, func() { started++ }))
	assert.Equal(t, 1, started)
	assert.Equal(t, db.BookDraft, e.books.Finished[0], "read before RetryAuto returns")
	assert.NotEmpty(t, e.auto.Published, "and published like any reading")

	t.Run("no slot before the run ends: never started", func(t *testing.T) {
		e.svc.slots, e.svc.queueWait = make(chan struct{}, 1), time.Minute
		e.svc.slots <- struct{}{}
		done, cancel := context.WithCancel(ctx)
		cancel()
		started = 0
		require.Nil(t, e.svc.RetryAuto(done, bookID, func() { started++ }))
		assert.Zero(t, started)
		assert.Equal(t, db.BookFailed, e.books.Finished[0])
	})

	t.Run("a book that cannot be claimed", func(t *testing.T) {
		e.svc.slots = nil
		e.books.ClaimRetryFn = func(context.Context, string, time.Time) (bool, error) { return false, nil }
		apiErr := e.svc.RetryAuto(ctx, bookID, func() { t.Fatal("not started") })
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusConflict, apiErr.Code)
	})
}

// fakeBookPublisher is the BookAutoPublisher of the backlog run; start says whether a retried book gets a slot.
type fakeBookPublisher struct {
	published map[string]int
	draft     map[string]bool
	errs      map[string]error
	retried   []string
	retryErr  map[string]*models.ApiError
	noSlot    map[string]bool
	// marked is what the repository had recorded when each reading started.
	marked map[string]bool
	repo   *mocks.AutoPublishRepository
}

func (f *fakeBookPublisher) AutoPublish(_ context.Context, id string) (int, bool, error) {
	return f.published[id], f.draft[id], f.errs[id]
}

func (f *fakeBookPublisher) RetryAuto(_ context.Context, id string, started func()) *models.ApiError {
	f.retried = append(f.retried, id)
	if err := f.retryErr[id]; err != nil {
		return err
	}
	if !f.noSlot[id] {
		f.marked[id] = f.repo.Retried[id]
		started()
	}
	return nil
}

func newBacklog() (*autoPublishService, *mocks.AutoPublishRepository, *fakeBookPublisher) {
	repo := &mocks.AutoPublishRepository{}
	books := &fakeBookPublisher{published: map[string]int{}, draft: map[string]bool{}, errs: map[string]error{},
		retryErr: map[string]*models.ApiError{}, noSlot: map[string]bool{}, marked: map[string]bool{}, repo: repo}
	svc := &autoPublishService{repo: repo, books: books, now: func() time.Time { return fixedNow },
		background: func(fn func(ctx context.Context)) { fn(context.Background()) }}
	return svc, repo, books
}

// failedBooks lists the failed books not yet marked, as the repository does.
func failedBooks(repo *mocks.AutoPublishRepository, all ...string) func(context.Context, int) ([]string, error) {
	return func(_ context.Context, limit int) ([]string, error) {
		out := []string{}
		for _, id := range all {
			if !repo.Retried[id] && len(out) < limit {
				out = append(out, id)
			}
		}
		return out, nil
	}
}

func TestBacklogRun(t *testing.T) {
	ctx := context.Background()
	svc, repo, books := newBacklog()
	repo.DraftBooksFn = func(context.Context, int) ([]string, error) { return []string{"draft-1", "draft-2", "draft-3"}, nil }
	repo.PublishedWithPendingFn = func(context.Context, int) ([]string, error) { return []string{"pub-1"}, nil }
	repo.FailedBooksFn = failedBooks(repo, "failed-1", "failed-2", "failed-3")
	short := NoteShortDetail
	var openOn time.Time
	repo.PendingOffersFn = func(_ context.Context, _ int, day time.Time) ([]*db.Job, error) {
		openOn = day
		return []*db.Job{
			{ID: "offer-ok", Title: "Stage PFE", Company: "Acme", Description: subject, Origin: db.OriginBoard},
			{ID: "offer-hidden", Title: "Stage PFE 2", Company: "Acme", Description: subject, Origin: db.OriginBoard},
			{ID: "offer-short", Title: "Stage PFE", Company: "Acme", Description: "court", Origin: db.OriginSite},
			{ID: "offer-noted", Title: "Stage", Company: "Acme", Description: "court", ReviewNote: &short},
			{ID: "offer-nocompany", Title: "Stage", Description: subject},
		}, nil
	}
	repo.PublishPendingFn = func(_ context.Context, id string) (bool, error) { return id != "offer-hidden", nil }
	repo.CountPendingTopicsFn = func(context.Context) (int, error) { return 7, nil }
	books.published["draft-1"], books.draft["draft-1"] = 4, true
	books.errs["draft-3"] = errors.New("down")
	books.published["pub-1"] = 2

	res, apiErr := svc.Start(ctx)
	require.Nil(t, apiErr)
	assert.True(t, res.Started)
	p := svc.Progress()
	assert.False(t, p.Running)
	require.NotNil(t, p.StartedAt)
	require.NotNil(t, p.FinishedAt)
	assert.Equal(t, 1, p.BooksPublished)
	assert.Equal(t, 6, p.TopicsPublished)
	assert.Equal(t, 7, p.TopicsLeft)
	assert.Equal(t, 1, p.OffersPublished, "the offer hidden meanwhile is not counted")
	assert.Equal(t, 2, p.Retried)
	assert.Equal(t, 1, p.Errors, "draft-3 failed")
	assert.Equal(t, []string{"failed-1", "failed-2"}, books.retried, "at most 2 failed books a run")
	assert.Equal(t, map[string]bool{"failed-1": false, "failed-2": false}, books.marked, "not marked before the reading starts")
	assert.True(t, repo.Retried["failed-1"] && repo.Retried["failed-2"], "marked once started")
	assert.Equal(t, []string{"offer-ok", "offer-hidden"}, repo.Published)
	assert.Equal(t, map[string]string{"offer-short": NoteShortDetail, "offer-nocompany": NoteNoCompany}, repo.Notes)
	assert.Equal(t, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), openOn, "closed offers are left out, by Tunis day")

	// The next run takes the next failed book; the two read already are never read again.
	res, apiErr = svc.Start(ctx)
	require.Nil(t, apiErr)
	assert.True(t, res.Started)
	assert.Equal(t, []string{"failed-1", "failed-2", "failed-3"}, books.retried)
	assert.Equal(t, 1, svc.Progress().Retried)
}

func TestBacklogRetryOutcomes(t *testing.T) {
	svc, repo, books := newBacklog()
	repo.FailedBooksFn = failedBooks(repo, "no-pdf", "busy")
	books.retryErr["no-pdf"] = &models.ApiError{Code: http.StatusNotFound, Error: errors.New("pdf not found")}
	books.retryErr["busy"] = &models.ApiError{Code: http.StatusConflict, Error: errors.New("being read")}
	_, apiErr := svc.Start(context.Background())
	require.Nil(t, apiErr)
	p := svc.Progress()
	assert.Equal(t, 0, p.Retried)
	assert.Equal(t, 1, p.Errors)
	assert.True(t, repo.Retried["no-pdf"], "can never be read again: marked, not tried every hour")
	assert.False(t, repo.Retried["busy"], "taken by another reading: left for later")

	svc, repo, books = newBacklog()
	repo.FailedBooksFn = failedBooks(repo, "waiting")
	books.noSlot["waiting"] = true
	_, apiErr = svc.Start(context.Background())
	require.Nil(t, apiErr)
	assert.Equal(t, 0, svc.Progress().Retried)
	assert.False(t, repo.Retried["waiting"], "never started: tried again next run")
}

func TestBacklogStart(t *testing.T) {
	ctx := context.Background()

	t.Run("one run at a time in an instance", func(t *testing.T) {
		svc, _, _ := newBacklog()
		var later func(context.Context)
		svc.background = func(fn func(context.Context)) { later = fn }
		res, apiErr := svc.Start(ctx)
		require.Nil(t, apiErr)
		assert.True(t, res.Started)
		assert.True(t, svc.Progress().Running)
		res, apiErr = svc.Start(ctx)
		require.Nil(t, apiErr)
		assert.False(t, res.Started, "a run is going on")
		later(ctx)
		assert.False(t, svc.Progress().Running)
		res, _ = svc.Start(ctx)
		assert.True(t, res.Started, "free again once the run ended")
	})

	t.Run("another instance holds the lock", func(t *testing.T) {
		svc, repo, _ := newBacklog()
		repo.TryLockFn = func(context.Context) (func(), bool, error) { return nil, false, nil }
		res, apiErr := svc.Start(ctx)
		require.Nil(t, apiErr)
		assert.False(t, res.Started)
		assert.False(t, svc.running.Load())
	})

	t.Run("the lock is given back after the run; a lock error is a 500", func(t *testing.T) {
		svc, repo, _ := newBacklog()
		unlocked := 0
		repo.TryLockFn = func(context.Context) (func(), bool, error) { return func() { unlocked++ }, true, nil }
		_, apiErr := svc.Start(ctx)
		require.Nil(t, apiErr)
		assert.Equal(t, 1, unlocked)

		repo.TryLockFn = func(context.Context) (func(), bool, error) { return nil, false, errors.New("down") }
		_, apiErr = svc.Start(ctx)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
		assert.False(t, svc.running.Load())
	})
}

func TestReviewNoteIsShown(t *testing.T) {
	ctx := context.Background()
	note := NoteShortDetail
	jobs := &mocks.JobRepository{GetByIDFn: func(context.Context, string) (*db.Job, error) {
		return &db.Job{ID: topicC, Title: "Stage", Company: "Acme", ReviewStatus: db.ReviewPending, ReviewNote: &note}, nil
	}}
	res, apiErr := NewReviewService(jobs, nil, nil).Get(ctx, topicC)
	require.Nil(t, apiErr)
	require.NotNil(t, res.ReviewNote)
	assert.Equal(t, NoteShortDetail, *res.ReviewNote)

	e := newBookEnv()
	e.books.TopicsFn = func(context.Context, string, int) ([]*db.BookTopic, error) {
		return []*db.BookTopic{{ID: topicC, ReviewStatus: db.ReviewPending, ReviewNote: &note}, {ID: topicA, ReviewStatus: db.ReviewPublished}}, nil
	}
	book, apiErr := e.svc.Get(ctx, bookID)
	require.Nil(t, apiErr)
	require.Len(t, book.Topics, 2)
	assert.Equal(t, &note, book.Topics[0].ReviewNote)
	assert.Nil(t, book.Topics[1].ReviewNote)
}
