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
	"9itchi-job-api/models/api"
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
	auto      *mocks.AutoPublishRepository
	offers    *fakeExtractor
	status    string
	published []string
	by        string
	reviewed  []string
}

func newAutoEnv(status string) *autoEnv {
	e := &autoEnv{bookEnv: newBookEnv(), auto: &mocks.AutoPublishRepository{}, offers: &fakeExtractor{offers: map[string]*ai.Offer{
		"Synchronisation hors ligne": {IsPFE: true, Skills: []string{"Kotlin", " ", "kotlin", "Room"}},
	}}, status: status}
	e.svc.auto, e.svc.offers = e.auto, e.offers
	city := "Sfax"
	e.books.GetByIDFn = func(context.Context, string) (*db.Book, error) {
		return &db.Book{ID: bookID, Company: "Novapay", City: &city, Status: e.status}, nil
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
	e.books.PublishFn = func(_ context.Context, id string, ids []string, by string, _ time.Time) (bool, error) {
		e.published, e.by = ids, by
		e.status = db.BookPublished
		return true, nil
	}
	e.jobs.SetReviewFn = func(_ context.Context, id, status, by string) (bool, error) {
		if status == db.ReviewPublished && by == "" {
			e.reviewed = append(e.reviewed, id)
		}
		return true, nil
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
		assert.Equal(t, []string{topicA, topicB}, e.published)
		assert.Equal(t, "", e.by, "published by no admin")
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

	t.Run("no topic publishable: the book stays draft", func(t *testing.T) {
		e := newAutoEnv(db.BookDraft)
		e.auto.PendingTopicsFn = func(context.Context, string, int) ([]*db.Job, error) {
			return []*db.Job{{ID: topicC, Title: "Tableau de bord", Company: "Novapay", Description: "Un tableau."}}, nil
		}
		n, published, err := e.svc.AutoPublish(ctx, bookID)
		require.NoError(t, err)
		assert.Zero(t, n)
		assert.False(t, published)
		assert.Nil(t, e.published, "Publish is not called")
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

	t.Run("a published book: its pending topics one by one", func(t *testing.T) {
		e := newAutoEnv(db.BookPublished)
		n, published, err := e.svc.AutoPublish(ctx, bookID)
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		assert.False(t, published, "the book was already published")
		assert.Nil(t, e.published)
		assert.Equal(t, []string{topicA, topicB}, e.reviewed)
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
		assert.Nil(t, e.published)
	})
}

func TestBookReadIsPublishedAutomatically(t *testing.T) {
	pdf := testpdf.Build("PFE Book 2027\nNovapay Systems", "Sujet NP-01\nSynchronisation hors ligne", "Sujet NP-02")
	e := newAutoEnv(db.BookDraft)
	_, apiErr := e.svc.Import(context.Background(), bookAdmin, "novapay.pdf", pdf, "")
	require.Nil(t, apiErr)
	assert.Equal(t, db.BookDraft, e.books.Finished[0])
	assert.Equal(t, []string{topicA, topicB}, e.published, "the reading ended as a draft: published with its complete topics")
	assert.Equal(t, NoteShortDetail, e.auto.Notes[topicC])

	e = newAutoEnv(db.BookDraft)
	e.ai.reply = func(int, ai.BookRequest) (*ai.Book, error) { return nil, ai.ErrUnavailable }
	_, apiErr = e.svc.Import(context.Background(), bookAdmin, "novapay.pdf", pdf, "")
	require.Nil(t, apiErr)
	assert.Equal(t, db.BookFailed, e.books.Finished[0])
	assert.Nil(t, e.published, "a failed reading publishes nothing")
}

// fakeBookPublisher is the BookAutoPublisher of the backlog run.
type fakeBookPublisher struct {
	published map[string]int
	draft     map[string]bool
	errs      map[string]error
	retried   []string
	retryErr  *models.ApiError
}

func (f *fakeBookPublisher) AutoPublish(_ context.Context, id string) (int, bool, error) {
	return f.published[id], f.draft[id], f.errs[id]
}

func (f *fakeBookPublisher) Retry(_ context.Context, id string) (*api.AdminBookResponse, *models.ApiError) {
	f.retried = append(f.retried, id)
	if f.retryErr != nil {
		return nil, f.retryErr
	}
	return &api.AdminBookResponse{}, nil
}

func newBacklog() (*autoPublishService, *mocks.AutoPublishRepository, *fakeBookPublisher, *mocks.JobRepository, *[]string) {
	repo := &mocks.AutoPublishRepository{}
	books := &fakeBookPublisher{published: map[string]int{}, draft: map[string]bool{}, errs: map[string]error{}}
	jobs := &mocks.JobRepository{}
	var offers []string
	jobs.SetReviewFn = func(_ context.Context, id, status, by string) (bool, error) {
		if status == db.ReviewPublished && by == "" {
			offers = append(offers, id)
		}
		return true, nil
	}
	svc := &autoPublishService{repo: repo, books: books, jobs: jobs, now: func() time.Time { return fixedNow },
		background: func(fn func(ctx context.Context)) { fn(context.Background()) }}
	return svc, repo, books, jobs, &offers
}

func TestBacklogRun(t *testing.T) {
	ctx := context.Background()
	svc, repo, books, _, offers := newBacklog()
	repo.DraftBooksFn = func(context.Context, int) ([]string, error) { return []string{"draft-1", "draft-2", "draft-3"}, nil }
	repo.PublishedWithPendingFn = func(context.Context, int) ([]string, error) { return []string{"pub-1"}, nil }
	repo.FailedBooksFn = func(context.Context, int) ([]string, error) { return []string{"failed-1", "failed-2"}, nil }
	short := NoteShortDetail
	repo.PendingOffersFn = func(context.Context, int) ([]*db.Job, error) {
		return []*db.Job{
			{ID: "offer-ok", Title: "Stage PFE", Company: "Acme", Description: subject, Origin: db.OriginBoard},
			{ID: "offer-short", Title: "Stage PFE", Company: "Acme", Description: "court", Origin: db.OriginSite},
			{ID: "offer-noted", Title: "Stage", Company: "Acme", Description: "court", ReviewNote: &short},
			{ID: "offer-nocompany", Title: "Stage", Description: subject},
		}, nil
	}
	repo.CountPendingTopicsFn = func(context.Context) (int, error) { return 7, nil }
	books.published["draft-1"], books.draft["draft-1"] = 4, true
	books.published["draft-2"] = 0
	books.errs["draft-3"] = errors.New("down")
	books.published["pub-1"] = 2
	books.retryErr = nil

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
	assert.Equal(t, 1, p.OffersPublished)
	assert.Equal(t, 2, p.Retried)
	assert.Equal(t, 1, p.Errors, "draft-3 failed")
	assert.Equal(t, []string{"failed-1", "failed-2"}, books.retried)
	assert.Equal(t, []string{"offer-ok"}, *offers)
	assert.Equal(t, map[string]string{"offer-short": NoteShortDetail, "offer-nocompany": NoteNoCompany}, repo.Notes)

	// The next run finds the same failed books (they failed again): each is retried once only.
	res, apiErr = svc.Start(ctx)
	require.Nil(t, apiErr)
	assert.True(t, res.Started)
	assert.Equal(t, []string{"failed-1", "failed-2"}, books.retried, "never read again a second time")
	assert.Equal(t, 0, svc.Progress().Retried)
}

func TestBacklogRetryError(t *testing.T) {
	svc, repo, books, _, _ := newBacklog()
	repo.FailedBooksFn = func(context.Context, int) ([]string, error) { return []string{"failed-1"}, nil }
	books.retryErr = &models.ApiError{Code: http.StatusNotFound, Error: errors.New("pdf not found")}
	_, apiErr := svc.Start(context.Background())
	require.Nil(t, apiErr)
	p := svc.Progress()
	assert.Equal(t, 0, p.Retried)
	assert.Equal(t, 1, p.Errors)
	assert.True(t, repo.Retried["failed-1"], "marked anyway: it is not tried again")
}

func TestBacklogStart(t *testing.T) {
	ctx := context.Background()

	t.Run("one run at a time in an instance", func(t *testing.T) {
		svc, _, _, _, _ := newBacklog()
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
		svc, repo, _, _, _ := newBacklog()
		repo.TryLockFn = func(context.Context) (func(), bool, error) { return nil, false, nil }
		res, apiErr := svc.Start(ctx)
		require.Nil(t, apiErr)
		assert.False(t, res.Started)
		assert.False(t, svc.running.Load())
	})

	t.Run("the lock is given back after the run; a lock error is a 500", func(t *testing.T) {
		svc, repo, _, _, _ := newBacklog()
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
