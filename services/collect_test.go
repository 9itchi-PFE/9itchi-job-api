package services

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"9itchi-job-api/core/feeds"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/pkg/ai"
	"9itchi-job-api/repositories"
	"9itchi-job-api/services/mocks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sourceID = "bbbbbbbb-cccc-4ddd-8eee-ffffffffffff"

type fakeReader struct {
	postings []feeds.Posting
	err      error
	got      []string
	mu       sync.Mutex
}

func (f *fakeReader) Read(_ context.Context, kind, board, careersURL string, places []string) ([]feeds.Posting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append([]string{kind, board, careersURL}, places...)
	return f.postings, f.err
}

type fakeExtractor struct {
	offers map[string]*ai.Offer
	err    error
	calls  []ai.ExtractRequest
	mu     sync.Mutex
	// hook runs at each call (nil: nothing).
	hook func()
}

func (f *fakeExtractor) ExtractOffer(_ context.Context, req ai.ExtractRequest) (*ai.Offer, error) {
	f.mu.Lock()
	f.calls = append(f.calls, req)
	f.mu.Unlock()
	if f.hook != nil {
		f.hook()
	}
	if f.err != nil {
		return nil, f.err
	}
	if o, ok := f.offers[req.Title]; ok {
		return o, nil
	}
	return &ai.Offer{IsPFE: true}, nil
}

// fakeBoards is a BoardReader; a nil EnabledFn enables every board.
type fakeBoards struct {
	FetchFn   func(ctx context.Context, kind string, cursor int) (feeds.BoardResult, error)
	EnabledFn func(kind string) bool
	mu        sync.Mutex
	Extra     []string // the last extra queries asked for
}

func (f *fakeBoards) Fetch(ctx context.Context, kind string, cursor int, extra []string) (feeds.BoardResult, error) {
	f.mu.Lock()
	f.Extra = extra
	f.mu.Unlock()
	return f.FetchFn(ctx, kind, cursor)
}

func (f *fakeBoards) Enabled(kind string) bool { return f.EnabledFn == nil || f.EnabledFn(kind) }

func newCollect(src *mocks.SourceRepository, jobs *mocks.JobRepository, r *fakeReader, x *fakeExtractor) *collectService {
	return &collectService{sources: src, jobs: jobs, reader: r, boards: &fakeBoards{}, ai: x, now: func() time.Time { return fixedNow }, aiSlots: make(chan struct{}, 4),
		background: func(fn func(context.Context)) { fn(context.Background()) }}
}

var medius = &db.Source{ID: sourceID, Company: "Medius", CareersURL: "https://career.medius.com/jobs", Kind: feeds.Page, Places: []string{"Tunis"}}

// agentsText is long enough to be published without an admin (minPublishDescription).
const agentsText = "Tu construis des agents IA avec LangGraph et Python, de la conception aux tests, avec l'équipe produit."

func TestCollectRun(t *testing.T) {
	stipend, months := 800, 6
	reader := &fakeReader{postings: []feeds.Posting{
		{Title: "End of Studies Internship - AI Agents", URL: "https://career.medius.com/jobs/1", Location: "Tunis", Text: agentsText},
		{Title: "Senior Backend Engineer", URL: "https://career.medius.com/jobs/2", Text: "5 years"},
		{Title: "Stage PFE Data", URL: "https://career.medius.com/jobs/3", Text: "Power BI"},
		{Title: "Summer Internship", URL: "https://career.medius.com/jobs/4", Text: "two months"},
		{Title: "Stage PFE sans lien"},
	}}
	extractor := &fakeExtractor{offers: map[string]*ai.Offer{
		"End of Studies Internship - AI Agents": {IsPFE: true, StipendTND: &stipend, DurationMonths: &months, WorkMode: "hybrid", StartsOn: "2027-02-01",
			Skills: []string{"Python", "LangGraph"}, Topic: "data", Company: "Medius AB"},
		"Summer Internship": {IsPFE: false},
	}}
	jobs := &mocks.JobRepository{
		KnownURLsFn: func(_ context.Context, urls []string) (map[string]bool, error) {
			assert.Equal(t, []string{"https://career.medius.com/jobs/1", "https://career.medius.com/jobs/3", "https://career.medius.com/jobs/4"}, urls,
				"only internships with a link are checked")
			return map[string]bool{"https://career.medius.com/jobs/3": true}, nil
		},
		UpsertFn: func(context.Context, *db.Job) (bool, bool, error) { return true, false, nil },
	}
	sources := &mocks.SourceRepository{GetByIDFn: func(context.Context, string) (*db.Source, error) { return medius, nil }}
	res, apiErr := newCollect(sources, jobs, reader, extractor).RunSource(context.Background(), sourceID)
	require.Nil(t, apiErr)
	assert.Equal(t, db.SourceRunning, res.State)
	assert.Equal(t, []string{"page", "", "https://career.medius.com/jobs", "Tunis"}, reader.got)

	require.Len(t, jobs.Upserted, 2, "the known offer is skipped; the summer internship is kept though it is not a PFE")
	j := jobs.Upserted[0]
	assert.Equal(t, "End of Studies Internship - AI Agents", j.Title)
	assert.Equal(t, "Medius", j.Company, "the source's company name, not the AI's")
	assert.Equal(t, "Medius", j.Source)
	assert.Equal(t, db.ReviewPublished, j.ReviewStatus, "read whole by the AI: online at once")
	assert.Equal(t, db.OriginSite, j.Origin)
	assert.Equal(t, sourceID, *j.SourceID)
	assert.Equal(t, 800, *j.StipendTND)
	assert.Equal(t, "hybrid", *j.WorkMode)
	assert.Equal(t, "data", *j.Topic)
	assert.Equal(t, agentsText, j.Description, "the page's own text is kept")
	require.Len(t, extractor.calls, 2)
	assert.Equal(t, "2026-06-01", extractor.calls[0].Today)

	require.Len(t, sources.Finished, 1)
	assert.Equal(t, mocks.Finished{ID: sourceID, State: db.SourceOK, Found: 5, Inserted: 2}, sources.Finished[0])
	require.Len(t, sources.Runs, 1)
	assert.Equal(t, 1, sources.Runs[0].Duplicates)
	assert.Equal(t, "collect", sources.Runs[0].Kind)
}

func TestCollectWithoutAI(t *testing.T) {
	reader := &fakeReader{postings: []feeds.Posting{{Title: "Stage PFE Web", URL: "https://x.example/o/1", Text: "React", Remote: true}}}
	jobs := &mocks.JobRepository{UpsertFn: func(context.Context, *db.Job) (bool, bool, error) { return false, false, nil }}
	sources := &mocks.SourceRepository{GetByIDFn: func(context.Context, string) (*db.Source, error) { return medius, nil }}
	_, apiErr := newCollect(sources, jobs, reader, &fakeExtractor{err: ai.ErrUnavailable}).RunSource(context.Background(), sourceID)
	require.Nil(t, apiErr)
	require.Len(t, jobs.Upserted, 1, "stored as found when ai-api is down; the admin completes it")
	assert.Equal(t, "remote", *jobs.Upserted[0].WorkMode)
	assert.Equal(t, db.ReviewPending, jobs.Upserted[0].ReviewStatus, "not read by the AI: waits for an admin")
	assert.Equal(t, mocks.Finished{ID: sourceID, State: db.SourceOK, Found: 1}, sources.Finished[0])
	assert.Equal(t, 1, sources.Runs[0].Duplicates, "an unchanged offer counts as a duplicate")
}

func TestCollectErrors(t *testing.T) {
	sources := &mocks.SourceRepository{GetByIDFn: func(context.Context, string) (*db.Source, error) { return medius, nil }}
	jobs := &mocks.JobRepository{}
	for err, want := range map[error]string{
		feeds.ErrBlocked:                          "Lecture refusée par robots.txt",
		errors.New("fetch x: status 404"):         "Erreur : page changée",
		context.DeadlineExceeded:                  "Trop long : collecte arrêtée",
		errors.New("fetch x: connection refused"): "Erreur : fetch x: connection refused",
	} {
		sources.Finished = nil
		_, apiErr := newCollect(sources, jobs, &fakeReader{err: err}, &fakeExtractor{}).RunSource(context.Background(), sourceID)
		require.Nil(t, apiErr)
		assert.Equal(t, db.SourceError, sources.Finished[0].State)
		assert.Equal(t, want, sources.Finished[0].Error)
	}

	sources.ClaimFn = func(context.Context, string) (bool, error) { return false, nil }
	_, apiErr := newCollect(sources, jobs, &fakeReader{}, &fakeExtractor{}).RunSource(context.Background(), sourceID)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusConflict, apiErr.Code)

	sources.GetByIDFn = func(context.Context, string) (*db.Source, error) { return nil, repositories.ErrNotFound }
	_, apiErr = newCollect(sources, jobs, &fakeReader{}, &fakeExtractor{}).RunSource(context.Background(), sourceID)
	assert.Equal(t, http.StatusNotFound, apiErr.Code)
	_, apiErr = newCollect(sources, jobs, &fakeReader{}, &fakeExtractor{}).RunSource(context.Background(), "x")
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
}

func TestRunDue(t *testing.T) {
	a, b := *medius, *medius
	a.ID, b.ID = "aaaaaaaa-0000-4000-8000-000000000001", "aaaaaaaa-0000-4000-8000-000000000002"
	sources := &mocks.SourceRepository{
		DueFn: func(_ context.Context, now time.Time) ([]*db.Source, error) {
			assert.Equal(t, fixedNow, now)
			return []*db.Source{&a, &b, nil}, nil
		},
		ClaimFn: func(_ context.Context, id string) (bool, error) { return id == a.ID, nil },
	}
	reader := &fakeReader{}
	res, apiErr := newCollect(sources, &mocks.JobRepository{}, reader, &fakeExtractor{}).RunDue(context.Background())
	require.Nil(t, apiErr)
	assert.Equal(t, 1, res.Started, "a source another worker claimed is left to it")
	require.Len(t, sources.Finished, 1)
	assert.Equal(t, a.ID, sources.Finished[0].ID)

	sources.DueFn = func(context.Context, time.Time) ([]*db.Source, error) { return nil, errors.New("down") }
	_, apiErr = newCollect(sources, &mocks.JobRepository{}, reader, &fakeExtractor{}).RunDue(context.Background())
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}

func TestSourcesCRUD(t *testing.T) {
	sources := &mocks.SourceRepository{
		CreateFn: func(_ context.Context, s *db.Source) (*db.Source, error) {
			out := *s
			out.ID = sourceID
			return &out, nil
		},
		UpdateFn: func(_ context.Context, s *db.Source) (*db.Source, error) { return s, nil },
		ListFn:   func(context.Context) ([]*db.Source, error) { return []*db.Source{medius, nil}, nil },
		DeleteFn: func(_ context.Context, id string) error {
			if id == sourceID {
				return nil
			}
			return repositories.ErrNotFound
		},
	}
	jobs := &mocks.JobRepository{StatsFn: func(_ context.Context, since, today time.Time) (*db.CollectStats, error) {
		assert.Equal(t, fixedNow.Add(-24*time.Hour), since)
		return &db.CollectStats{Online: 412, OnlineFromBook: 96, New24h: 38, Duplicates24h: 57, Expired: 21, Pending: 3}, nil
	}}
	svc := newCollect(sources, jobs, &fakeReader{}, &fakeExtractor{})
	ctx := context.Background()

	res, apiErr := svc.CreateSource(ctx, api.SourceRequest{Company: " InstaDeep ", CareersURL: "https://jobs.eu.lever.co/instadeep", Places: []string{"Tunis", " tunis ", ""}})
	require.Nil(t, apiErr)
	assert.Equal(t, "lever_eu", res.Kind)
	assert.Equal(t, "instadeep", res.Board)
	assert.Equal(t, 24, res.EveryHours)
	assert.True(t, res.Enabled)
	assert.Equal(t, []string{"Tunis"}, sources.Saved.Places)

	no := false
	_, apiErr = svc.CreateSource(ctx, api.SourceRequest{Company: "X", CareersURL: "https://x.example/careers", Kind: "greenhouse", Board: "x", Enabled: &no, EveryHours: 6})
	require.Nil(t, apiErr)
	assert.Equal(t, "greenhouse", sources.Saved.Kind, "an admin may set the kind")
	assert.False(t, sources.Saved.Enabled)

	for _, bad := range []api.SourceRequest{
		{Company: " ", CareersURL: "https://x.example"},
		{Company: "X", CareersURL: "ftp://x.example"},
		{Company: "X", CareersURL: "https://x.example/careers", Kind: "lever"},
	} {
		_, apiErr = svc.CreateSource(ctx, bad)
		require.NotNil(t, apiErr, fmt.Sprint(bad))
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	}
	sources.CreateFn = func(context.Context, *db.Source) (*db.Source, error) { return nil, repositories.ErrConflict }
	_, apiErr = svc.CreateSource(ctx, api.SourceRequest{Company: "X", CareersURL: "https://x.example"})
	assert.Equal(t, http.StatusConflict, apiErr.Code)

	up, apiErr := svc.UpdateSource(ctx, sourceID, api.SourceRequest{Company: "Medius", CareersURL: "https://career.medius.com/jobs"})
	require.Nil(t, apiErr)
	assert.Equal(t, sourceID, up.ID)
	sources.UpdateFn = func(context.Context, *db.Source) (*db.Source, error) { return nil, repositories.ErrNotFound }
	_, apiErr = svc.UpdateSource(ctx, sourceID, api.SourceRequest{Company: "Medius", CareersURL: "https://career.medius.com/jobs"})
	assert.Equal(t, http.StatusNotFound, apiErr.Code)

	list, apiErr := svc.ListSources(ctx)
	require.Nil(t, apiErr)
	require.Len(t, list.Items, 1)
	assert.Equal(t, api.CollectStats{Online: 412, OnlineFromBook: 96, New24h: 38, Duplicates24h: 57, Expired24h: 21, Pending: 3}, list.Stats)
	assert.Equal(t, []string{"Tunis"}, list.Items[0].Places)

	assert.Nil(t, svc.DeleteSource(ctx, sourceID))
	assert.Equal(t, http.StatusNotFound, svc.DeleteSource(ctx, "00000000-0000-4000-8000-000000000000").Code)
	assert.Equal(t, http.StatusBadRequest, svc.DeleteSource(ctx, "x").Code)
}

func TestIngestPublishFlag(t *testing.T) {
	repo := &mocks.JobRepository{UpsertFn: func(context.Context, *db.Job) (bool, bool, error) { return true, false, nil }}
	item := api.IngestJobItem{Title: "T", Company: "C", SourceURL: "https://x.io"}
	_, apiErr := newSvc(repo).IngestJobs(context.Background(), api.IngestJobsRequest{Source: "s", Jobs: []api.IngestJobItem{item}})
	require.Nil(t, apiErr)
	assert.Equal(t, db.ReviewPending, repo.Upserted[0].ReviewStatus, "ingested offers wait for review")
	assert.Equal(t, db.OriginFeed, repo.Upserted[0].Origin)
	_, apiErr = newSvc(repo).IngestJobs(context.Background(), api.IngestJobsRequest{Source: "s", Publish: true, Jobs: []api.IngestJobItem{item}})
	require.Nil(t, apiErr)
	assert.Equal(t, db.ReviewPublished, repo.Upserted[1].ReviewStatus)
}

func TestGetJobHidesUnpublished(t *testing.T) {
	repo := &mocks.JobRepository{GetByIDFn: func(context.Context, string) (*db.Job, error) {
		return &db.Job{ID: jobID, ReviewStatus: db.ReviewPending}, nil
	}}
	_, apiErr := newSvc(repo).GetJob(context.Background(), userID, jobID)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusNotFound, apiErr.Code, "a student never sees an offer waiting for review")
}

func TestCleanupRecordsARun(t *testing.T) {
	runs := &mocks.SourceRepository{}
	repo := &mocks.JobRepository{DeleteOlderThanFn: func(context.Context, time.Time) (int64, error) { return 21, nil }}
	svc := newSvc(repo)
	svc.runs = runs
	_, apiErr := svc.CleanupExpired(context.Background(), 0)
	require.Nil(t, apiErr)
	require.Len(t, runs.Runs, 1)
	assert.Equal(t, db.Run{Kind: "cleanup", Removed: 21}, runs.Runs[0])
}

func TestRunAll(t *testing.T) {
	ok, off, paused, capped := *medius, *medius, *medius, *medius
	ok.ID, off.ID, paused.ID, capped.ID = "aaaaaaaa-0000-4000-8000-000000000001", "aaaaaaaa-0000-4000-8000-000000000002",
		"aaaaaaaa-0000-4000-8000-000000000003", "aaaaaaaa-0000-4000-8000-000000000004"
	ok.Enabled, paused.Enabled, capped.Enabled, off.Enabled = true, true, true, false
	until := fixedNow.Add(time.Hour)
	paused.BlockedUntil = &until
	month := fixedNow
	capped.MonthlyCap, capped.CallsUsed, capped.CallsMonth = 10, 10, &month
	sources := &mocks.SourceRepository{
		ListFn: func(context.Context) ([]*db.Source, error) {
			return []*db.Source{&ok, &off, &paused, &capped, nil}, nil
		},
		ClaimFn: func(context.Context, string) (bool, error) { return true, nil },
	}
	res, apiErr := newCollect(sources, &mocks.JobRepository{}, &fakeReader{}, &fakeExtractor{}).RunAll(context.Background())
	require.Nil(t, apiErr)
	assert.Equal(t, 1, res.Started)
	assert.Equal(t, 4, res.Skipped)
	require.Len(t, sources.Finished, 1)
	assert.Equal(t, ok.ID, sources.Finished[0].ID)
}

func TestInternshipFirst(t *testing.T) {
	c := []feeds.Posting{{Title: "Backend Engineer"}, {Title: "Stage PFE Go"}, {Title: "Data Engineer"}, {Title: "Software Engineering Intern"}}
	internshipFirst(c)
	assert.Equal(t, []string{"Stage PFE Go", "Software Engineering Intern", "Backend Engineer", "Data Engineer"}, []string{c[0].Title, c[1].Title, c[2].Title, c[3].Title})
}
