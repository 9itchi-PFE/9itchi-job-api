package services

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/repositories"
	"9itchi-job-api/services/mocks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var fixedNow = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

const userID = "11111111-2222-3333-4444-555555555555"

// noPrefs is a preferences repository of a student who has not answered screen 1.3.
func noPrefs() *mocks.PreferencesRepository {
	return &mocks.PreferencesRepository{GetFn: func(context.Context, string) (*db.Preferences, error) { return nil, repositories.ErrNotFound }}
}

func newSvc(repo *mocks.JobRepository) *jobService {
	return &jobService{repo: repo, prefs: noPrefs(), books: &mocks.BookRepository{}, now: func() time.Time { return fixedNow }}
}

func TestNormalizeContractType(t *testing.T) {
	cases := map[string]string{
		"Full-Time": "full_time", " full time ": "full_time", "CDI": "full_time",
		"part_time": "part_time", "Contract": "contract", "Stage": "internship",
		"Freelance": "freelance", "": "other", "weird": "other",
	}
	for in, want := range cases {
		assert.Equal(t, want, NormalizeContractType(in), in)
	}
}

func TestJobHashNormalises(t *testing.T) {
	assert.Equal(t, JobHash("Go Dev", "ACME", "Paris"), JobHash("  go dev ", "acme", " PARIS "))
	assert.NotEqual(t, JobHash("Go Dev", "ACME", "Paris"), JobHash("Go Dev", "ACME", "Lyon"))
}

func TestIngestJobs(t *testing.T) {
	good := api.IngestJobItem{Title: "Go Dev", Company: "Acme", Location: "Paris", ContractType: "Full-Time", SourceURL: "https://x.io/1"}
	newer := api.IngestJobItem{Title: "Dup", Company: "Acme", SourceURL: "http://x.io/2", PostedAt: "2026-05-30"}
	same := api.IngestJobItem{Title: "Same", Company: "Acme", SourceURL: "http://x.io/3"}
	bad := []api.IngestJobItem{
		{Company: "Acme", SourceURL: "https://x.io"},
		{Title: "T", SourceURL: "https://x.io"},
		{Title: "T", Company: "C", SourceURL: "ftp://x.io"},
		{Title: "T", Company: "C", SourceURL: "not a url"},
		{Title: "T", Company: "C", SourceURL: "https://x.io", PostedAt: "yesterday"},
	}
	repo := &mocks.JobRepository{UpsertFn: func(_ context.Context, j *db.Job) (bool, bool, error) {
		switch j.Title {
		case "Dup":
			return false, true, nil
		case "Same":
			return false, false, nil
		}
		return true, false, nil
	}}
	req := api.IngestJobsRequest{Source: "jobbot", Jobs: append([]api.IngestJobItem{good, newer, same}, bad...)}

	res, apiErr := newSvc(repo).IngestJobs(context.Background(), req)

	require.Nil(t, apiErr)
	assert.Equal(t, 8, res.Received)
	assert.Equal(t, 1, res.Inserted)
	assert.Equal(t, 1, res.Updated)
	assert.Equal(t, 5, res.Rejected)
	require.Len(t, res.Errors, 5)
	assert.Equal(t, 3, res.Errors[0].Index)
	require.Len(t, repo.Upserted, 3)
	assert.Equal(t, "full_time", repo.Upserted[0].ContractType)
	assert.Equal(t, "jobbot", repo.Upserted[0].Source)
	assert.Equal(t, fixedNow, repo.Upserted[0].PostedAt)
	assert.Equal(t, "other", repo.Upserted[1].ContractType)
	assert.Equal(t, JobHash("Go Dev", "Acme", "Paris"), repo.Upserted[0].Hash)
}

func TestIngestJobsClampsFutureDate(t *testing.T) {
	repo := &mocks.JobRepository{UpsertFn: func(context.Context, *db.Job) (bool, bool, error) { return true, false, nil }}
	req := api.IngestJobsRequest{Source: "s", Jobs: []api.IngestJobItem{{Title: "T", Company: "C", SourceURL: "https://x.io", PostedAt: "2030-01-01"}}}
	_, apiErr := newSvc(repo).IngestJobs(context.Background(), req)
	require.Nil(t, apiErr)
	assert.Equal(t, fixedNow, repo.Upserted[0].PostedAt)
}

func TestIngestJobsErrors(t *testing.T) {
	t.Run("repo error rejects item, no detail leaked", func(t *testing.T) {
		repo := &mocks.JobRepository{UpsertFn: func(context.Context, *db.Job) (bool, bool, error) { return false, false, errors.New("pg boom") }}
		req := api.IngestJobsRequest{Source: "s", Jobs: []api.IngestJobItem{{Title: "T", Company: "C", SourceURL: "https://x.io"}}}
		res, apiErr := newSvc(repo).IngestJobs(context.Background(), req)
		require.Nil(t, apiErr)
		assert.Equal(t, 1, res.Rejected)
		assert.Equal(t, "storage error", res.Errors[0].Reason)
	})
	t.Run("blank source", func(t *testing.T) {
		_, apiErr := newSvc(&mocks.JobRepository{}).IngestJobs(context.Background(), api.IngestJobsRequest{Source: "  "})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	})
	t.Run("over 500", func(t *testing.T) {
		_, apiErr := newSvc(&mocks.JobRepository{}).IngestJobs(context.Background(),
			api.IngestJobsRequest{Source: "s", Jobs: make([]api.IngestJobItem, 501)})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	})
}

func TestListJobs(t *testing.T) {
	repo := &mocks.JobRepository{SearchFn: func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) {
		return []*db.JobSummary{{ID: "1", Title: "T", Snippet: "s"}}, 41, nil
	}}
	res, apiErr := newSvc(repo).ListJobs(context.Background(), userID, api.ListJobsQuery{
		Q: " go ", Sort: "relevance", Page: 3, PageSize: 10, PostedAfter: "2026-05-01", ContractType: "internship",
	})
	require.Nil(t, apiErr)
	assert.Equal(t, 41, res.Total)
	assert.Equal(t, 3, res.Page)
	require.Len(t, res.Items, 1)
	assert.Equal(t, "s", res.Items[0].Snippet)
	assert.Equal(t, "go", repo.Filter.Query)
	assert.Equal(t, db.OrderRelevance, repo.Filter.Order)
	assert.Equal(t, userID, repo.Filter.UserID)
	assert.False(t, repo.Filter.SavedOnly)
	assert.Equal(t, 20, repo.Filter.Offset)
	assert.Equal(t, 10, repo.Filter.Limit)
	require.NotNil(t, repo.Filter.PostedAfter)
}

func TestListJobsDefaultsAndErrors(t *testing.T) {
	repo := &mocks.JobRepository{SearchFn: func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) { return nil, 0, nil }}
	res, apiErr := newSvc(repo).ListJobs(context.Background(), userID, api.ListJobsQuery{})
	require.Nil(t, apiErr)
	assert.Equal(t, 1, res.Page)
	assert.Equal(t, 20, res.PageSize)
	assert.NotNil(t, res.Items)

	_, apiErr = newSvc(repo).ListJobs(context.Background(), userID, api.ListJobsQuery{PostedAfter: "nope"})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)

	repo.SearchFn = func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) { return nil, 0, errors.New("x") }
	_, apiErr = newSvc(repo).ListJobs(context.Background(), userID, api.ListJobsQuery{})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
	assert.NotContains(t, apiErr.Error.Error(), "x\n")
}

func TestGetJob(t *testing.T) {
	const id = "123e4567-e89b-12d3-a456-426614174000"
	tests := []struct {
		name string
		id   string
		repo func(context.Context, string) (*db.Job, error)
		code int
	}{
		{"ok", id, func(context.Context, string) (*db.Job, error) {
			return &db.Job{ID: id, Description: strings.Repeat("a", 500)}, nil
		}, 0},
		{"bad id", "abc", nil, 400},
		{"not found", id, func(context.Context, string) (*db.Job, error) { return nil, repositories.ErrNotFound }, 404},
		{"db error", id, func(context.Context, string) (*db.Job, error) { return nil, errors.New("boom") }, 500},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, apiErr := newSvc(&mocks.JobRepository{GetByIDFn: tc.repo}).GetJob(context.Background(), userID, tc.id)
			if tc.code == 0 {
				require.Nil(t, apiErr)
				assert.Len(t, res.Description, 500)
				return
			}
			require.NotNil(t, apiErr)
			assert.Equal(t, tc.code, apiErr.Code)
		})
	}
}

func TestGetJobCarriesTheCompanyDomain(t *testing.T) {
	const id = "123e4567-e89b-12d3-a456-426614174000"
	mail := "rh@vermeg.com.tn"
	get := func(j *db.Job) string {
		repo := &mocks.JobRepository{GetByIDFn: func(context.Context, string) (*db.Job, error) { j.ID = id; return j, nil }}
		res, apiErr := newSvc(repo).GetJob(context.Background(), userID, id)
		require.Nil(t, apiErr)
		return res.CompanyDomain
	}
	assert.Equal(t, "vermeg.com.tn", get(&db.Job{Company: "Vermeg", ApplyEmail: &mail, SourceURL: "https://www.tanitjobs.com/job/1"}), "the apply address is the company's own")
	assert.Equal(t, "vermeg.com", get(&db.Job{Company: "Vermeg", SourceURL: "https://careers.vermeg.com/jobs/1"}), "the company's own careers page")
	assert.Empty(t, get(&db.Job{Company: "Vermeg", SourceURL: "https://www.tanitjobs.com/job/1"}), "a job board is not the company")
}

func TestRecommendedIsTheFirstPageOfForYou(t *testing.T) {
	var got db.JobFilter
	repo := &mocks.JobRepository{SearchFn: func(_ context.Context, f db.JobFilter) ([]*db.JobSummary, int, error) {
		got = f
		return []*db.JobSummary{{ID: "j1", Title: "Embarqué"}}, 1, nil
	}}
	res, apiErr := newSvc(repo).RecommendedJobs(context.Background(), userID)
	require.Nil(t, apiErr)
	require.Len(t, res.Items, 1)
	assert.Equal(t, 10, got.Limit)
	assert.Equal(t, 0, got.Offset)
	assert.Equal(t, "closing", got.Order, "closing soonest first")

	_, apiErr = newSvc(repo).RecommendedJobs(context.Background(), "not-a-uuid")
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
}

func TestPublicJob(t *testing.T) {
	const id = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	stipend := 800
	past, future := fixedNow.AddDate(0, 0, -1), fixedNow.AddDate(0, 0, 3)
	bookID := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	job := func(status string, closes *time.Time, book *string) *db.Job {
		return &db.Job{ID: id, Title: "Synchronisation hors ligne", Company: "Novapay Systems", Location: "Sfax",
			ReviewStatus: status, StipendTND: &stipend, ClosesOn: closes, BookID: book, Description: "Sujet", PostedAt: fixedNow}
	}
	svc := func(j *db.Job, err error) *jobService {
		s := newSvc(&mocks.JobRepository{GetByIDFn: func(_ context.Context, got string) (*db.Job, error) {
			assert.Equal(t, id, got)
			return j, err
		}})
		s.books = &mocks.BookRepository{GetByIDFn: func(context.Context, string) (*db.Book, error) {
			return &db.Book{ID: bookID, Company: "Novapay Systems", Title: "PFE book 2027", Status: db.BookPublished}, nil
		}}
		return s
	}

	res, apiErr := svc(job(db.ReviewPublished, &future, &bookID), nil).PublicJob(context.Background(), strings.ToUpper(id))
	require.Nil(t, apiErr)
	assert.Equal(t, "Synchronisation hors ligne", res.Title)
	assert.Equal(t, 800, *res.StipendTND)
	assert.False(t, res.Closed)
	assert.Equal(t, "PFE book 2027", res.BookTitle)
	assert.Equal(t, &bookID, res.BookID)
	assert.Equal(t, fixedNow, res.PostedAt, "the date search engines show")
	assert.Equal(t, "TN", res.CountryCode, "Sfax is in Tunisia")

	res, apiErr = svc(job("", &past, nil), nil).PublicJob(context.Background(), id)
	require.Nil(t, apiErr)
	assert.True(t, res.Closed, "a closed offer still opens, marked closed")
	assert.Empty(t, res.BookTitle)
	assert.Nil(t, res.BookID)

	for name, tc := range map[string]struct {
		id   string
		j    *db.Job
		err  error
		code int
	}{
		"not a uuid":    {"x", nil, nil, http.StatusBadRequest},
		"unknown":       {id, nil, repositories.ErrNotFound, http.StatusNotFound},
		"not published": {id, job(db.ReviewPending, nil, nil), nil, http.StatusNotFound},
		"hidden":        {id, job(db.ReviewHidden, nil, nil), nil, http.StatusNotFound},
		"db down":       {id, nil, errors.New("down"), http.StatusInternalServerError},
	} {
		_, apiErr := svc(tc.j, tc.err).PublicJob(context.Background(), tc.id)
		require.NotNil(t, apiErr, name)
		assert.Equal(t, tc.code, apiErr.Code, name)
	}
}

func TestCleanupExpired(t *testing.T) {
	repo := &mocks.JobRepository{DeleteOlderThanFn: func(context.Context, time.Time) (int64, error) { return 4, nil }}
	svc := newSvc(repo)

	res, apiErr := svc.CleanupExpired(context.Background(), 0)
	require.Nil(t, apiErr)
	assert.EqualValues(t, 4, res.Deleted)
	assert.Equal(t, fixedNow.AddDate(0, 0, -60), repo.Cutoff)

	_, apiErr = svc.CleanupExpired(context.Background(), 30)
	require.Nil(t, apiErr)
	assert.Equal(t, fixedNow.AddDate(0, 0, -30), repo.Cutoff)

	_, apiErr = svc.CleanupExpired(context.Background(), 3)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)

	repo.DeleteOlderThanFn = func(context.Context, time.Time) (int64, error) { return 0, errors.New("x") }
	_, apiErr = svc.CleanupExpired(context.Background(), 10)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}

func TestNormalizeWorkMode(t *testing.T) {
	cases := map[string]string{
		"on_site": "on_site", "Sur place": "on_site", "présentiel": "on_site",
		"Hybride": "hybrid", "hybrid": "hybrid",
		"À distance": "remote", "remote": "remote", "Télétravail": "remote", "": "",
	}
	for in, want := range cases {
		got, ok := NormalizeWorkMode(in)
		assert.True(t, ok, in)
		assert.Equal(t, want, got, in)
	}
	_, ok := NormalizeWorkMode("sometimes")
	assert.False(t, ok)
}

func TestIngestJobsPFEFields(t *testing.T) {
	stipend, months, page, places := 800, 6, 5, 2
	full := api.IngestJobItem{
		Title: "Synchronisation hors ligne", Company: "Novapay", Location: "Sfax", ContractType: "stage",
		SourceURL: "https://novapay.example/pfe/1", StipendTND: &stipend, DurationMonths: &months,
		WorkMode: "Hybride", StartsOn: "2027-02-03", ClosesOn: "2026-12-15",
		Skills: []string{" C++ ", "Linux", "c++", ""}, PairOK: true,
		BookID: "123E4567-E89B-12D3-A456-426614174000", ApplyEmail: "rh@novapay.example",
		Ref: " NP-01 ", PdfPage: &page, Places: &places, Topic: "embedded",
	}
	repo := &mocks.JobRepository{UpsertFn: func(context.Context, *db.Job) (bool, bool, error) { return true, false, nil }}
	svc := newSvc(repo)
	var asked []string
	svc.books = &mocks.BookRepository{ExistingFn: func(_ context.Context, ids []string) (map[string]bool, error) {
		asked = ids
		return map[string]bool{"123e4567-e89b-12d3-a456-426614174000": true}, nil
	}}
	res, apiErr := svc.IngestJobs(context.Background(), api.IngestJobsRequest{Source: "pfe_book", Jobs: []api.IngestJobItem{full}})
	require.Nil(t, apiErr)
	require.Equal(t, 1, res.Inserted)
	j := repo.Upserted[0]
	assert.Equal(t, 800, *j.StipendTND)
	assert.Equal(t, 6, *j.DurationMonths)
	assert.Equal(t, "hybrid", *j.WorkMode)
	assert.Equal(t, time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC), *j.StartsOn)
	assert.Equal(t, time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), *j.ClosesOn)
	assert.Equal(t, []string{"C++", "Linux"}, j.Skills, "trimmed, deduplicated case-insensitively, blanks dropped")
	assert.True(t, j.PairOK)
	assert.Equal(t, "123e4567-e89b-12d3-a456-426614174000", *j.BookID)
	assert.Equal(t, "rh@novapay.example", *j.ApplyEmail)
	assert.Equal(t, []string{"123e4567-e89b-12d3-a456-426614174000"}, asked, "book ids checked once, lower-cased")
	assert.Equal(t, "NP-01", *j.Ref)
	assert.Equal(t, 5, *j.PdfPage)
	assert.Equal(t, 2, *j.Places)
	assert.Equal(t, "embedded", *j.Topic)

	minimal := api.IngestJobItem{Title: "T", Company: "C", SourceURL: "https://x.io"}
	repo.Upserted = nil
	_, apiErr = newSvc(repo).IngestJobs(context.Background(), api.IngestJobsRequest{Source: "s", Jobs: []api.IngestJobItem{minimal}})
	require.Nil(t, apiErr)
	m := repo.Upserted[0]
	assert.Nil(t, m.StipendTND)
	assert.Nil(t, m.WorkMode)
	assert.Nil(t, m.ClosesOn)
	assert.Nil(t, m.ApplyEmail)
	assert.Nil(t, m.Ref)
	assert.Nil(t, m.Topic)
	assert.Equal(t, []string{}, m.Skills)
}

func TestIngestJobsRejectsUnknownBook(t *testing.T) {
	repo := &mocks.JobRepository{UpsertFn: func(context.Context, *db.Job) (bool, bool, error) { return true, false, nil }}
	it := api.IngestJobItem{Title: "T", Company: "C", SourceURL: "https://x.io", BookID: "123e4567-e89b-12d3-a456-426614174000"}
	res, apiErr := newSvc(repo).IngestJobs(context.Background(), api.IngestJobsRequest{Source: "s", Jobs: []api.IngestJobItem{it}})
	require.Nil(t, apiErr)
	require.Equal(t, 1, res.Rejected)
	assert.Equal(t, "book_id is not a known PFE book", res.Errors[0].Reason)
	assert.Empty(t, repo.Upserted)

	svc := newSvc(repo)
	svc.books = &mocks.BookRepository{ExistingFn: func(context.Context, []string) (map[string]bool, error) { return nil, errors.New("down") }}
	_, apiErr = svc.IngestJobs(context.Background(), api.IngestJobsRequest{Source: "s", Jobs: []api.IngestJobItem{it}})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}

func TestIngestJobsRejectsBadPFEFields(t *testing.T) {
	neg, zero := -1, 0
	base := func() api.IngestJobItem {
		return api.IngestJobItem{Title: "T", Company: "C", SourceURL: "https://x.io"}
	}
	with := func(f func(*api.IngestJobItem)) api.IngestJobItem { it := base(); f(&it); return it }
	many := make([]string, 31)
	for i := range many {
		many[i] = strings.Repeat("s", i+1)
	}
	cases := map[string]api.IngestJobItem{
		"stipend_tnd must be between 0 and 100000":                                    with(func(it *api.IngestJobItem) { it.StipendTND = &neg }),
		"duration_months must be between 1 and 12":                                    with(func(it *api.IngestJobItem) { it.DurationMonths = &zero }),
		"work_mode must be on_site, hybrid or remote":                                 with(func(it *api.IngestJobItem) { it.WorkMode = "sometimes" }),
		"starts_on must be YYYY-MM-DD":                                                with(func(it *api.IngestJobItem) { it.StartsOn = "03/02/2027" }),
		"closes_on must be YYYY-MM-DD":                                                with(func(it *api.IngestJobItem) { it.ClosesOn = "soon" }),
		"too many skills (max 30)":                                                    with(func(it *api.IngestJobItem) { it.Skills = many }),
		"skill too long (max 50 characters)":                                          with(func(it *api.IngestJobItem) { it.Skills = []string{strings.Repeat("x", 51)} }),
		"book_id must be a uuid":                                                      with(func(it *api.IngestJobItem) { it.BookID = "book-1" }),
		"apply_email must be a plain email address":                                   with(func(it *api.IngestJobItem) { it.ApplyEmail = "RH <rh@x.io>" }),
		"ref too long (max 20 characters)":                                            with(func(it *api.IngestJobItem) { it.Ref = strings.Repeat("r", 21) }),
		"pdf_page must be between 1 and 500":                                          with(func(it *api.IngestJobItem) { it.PdfPage = &zero }),
		"places must be between 1 and 50":                                             with(func(it *api.IngestJobItem) { it.Places = &neg }),
		"topic must be one of embedded, web, mobile, data, cloud, security, networks": with(func(it *api.IngestJobItem) { it.Topic = "ai" }),
	}
	for want, it := range cases {
		repo := &mocks.JobRepository{UpsertFn: func(context.Context, *db.Job) (bool, bool, error) { return true, false, nil }}
		res, apiErr := newSvc(repo).IngestJobs(context.Background(), api.IngestJobsRequest{Source: "s", Jobs: []api.IngestJobItem{it}})
		require.Nil(t, apiErr, want)
		require.Equal(t, 1, res.Rejected, want)
		assert.Equal(t, want, res.Errors[0].Reason)
		assert.Empty(t, repo.Upserted, want)
	}
}

func TestListJobsPFEFilters(t *testing.T) {
	repo := &mocks.JobRepository{SearchFn: func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) { return nil, 0, nil }}

	_, apiErr := newSvc(repo).ListJobs(context.Background(), userID, api.ListJobsQuery{Paid: true, Flexible: true, EasyApply: true, PairOK: true})
	require.Nil(t, apiErr)
	assert.True(t, repo.Filter.Paid)
	assert.True(t, repo.Filter.Flexible)
	assert.True(t, repo.Filter.EasyApply)
	assert.True(t, repo.Filter.PairOK)
	require.NotNil(t, repo.Filter.OpenOn, "closed offers are hidden by default")
	assert.Equal(t, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), *repo.Filter.OpenOn)

	_, apiErr = newSvc(repo).ListJobs(context.Background(), userID, api.ListJobsQuery{IncludeClosed: true})
	require.Nil(t, apiErr)
	assert.Nil(t, repo.Filter.OpenOn)
}

func TestApplyInfo(t *testing.T) {
	const id = "123e4567-e89b-12d3-a456-426614174000"
	mail := "rh@acme.tn"
	past := fixedNow.AddDate(0, 0, -3)
	future := fixedNow.AddDate(0, 0, 3)
	get := func(j *db.Job, err error) *mocks.JobRepository {
		return &mocks.JobRepository{GetByIDFn: func(context.Context, string) (*db.Job, error) { return j, err }}
	}

	res, apiErr := newSvc(get(&db.Job{ID: id, Title: "T", Company: "Acme", ApplyEmail: &mail, ClosesOn: &future, ReviewStatus: db.ReviewPublished}, nil)).
		ApplyInfo(context.Background(), id)
	require.Nil(t, apiErr)
	assert.Equal(t, "rh@acme.tn", res.ApplyEmail)
	assert.True(t, res.Open)
	assert.Equal(t, future.Format("2006-01-02"), res.ClosesOn)

	res, apiErr = newSvc(get(&db.Job{ID: id, ClosesOn: &past}, nil)).ApplyInfo(context.Background(), id)
	require.Nil(t, apiErr)
	assert.False(t, res.Open)
	assert.Empty(t, res.ApplyEmail)

	res, apiErr = newSvc(get(&db.Job{ID: id}, nil)).ApplyInfo(context.Background(), id)
	require.Nil(t, apiErr)
	assert.True(t, res.Open)
	assert.Empty(t, res.ClosesOn)

	for name, tc := range map[string]struct {
		id   string
		repo *mocks.JobRepository
		code int
	}{
		"bad id":      {"abc", get(nil, nil), 400},
		"not found":   {id, get(nil, repositories.ErrNotFound), 404},
		"unpublished": {id, get(&db.Job{ID: id, ReviewStatus: db.ReviewPending}, nil), 404},
		"db error":    {id, get(nil, errors.New("boom")), 500},
	} {
		_, apiErr := newSvc(tc.repo).ApplyInfo(context.Background(), tc.id)
		require.NotNil(t, apiErr, name)
		assert.Equal(t, tc.code, apiErr.Code, name)
	}
}

func TestPublicIndex(t *testing.T) {
	at := fixedNow.Add(-time.Hour)
	var day time.Time
	s := newSvc(&mocks.JobRepository{PublicIndexFn: func(_ context.Context, openOn time.Time, limit int) ([]db.JobIndexEntry, error) {
		day = openOn
		assert.Equal(t, publicIndexMax, limit)
		return []db.JobIndexEntry{{ID: "j1", UpdatedAt: at}}, nil
	}})
	res, apiErr := s.PublicIndex(context.Background())
	require.Nil(t, apiErr)
	assert.Equal(t, []api.PublicJobIndexItem{{ID: "j1", UpdatedAt: at}}, res.Items)
	assert.Equal(t, s.today(), day, "still open today")

	s = newSvc(&mocks.JobRepository{PublicIndexFn: func(context.Context, time.Time, int) ([]db.JobIndexEntry, error) { return nil, errors.New("down") }})
	_, apiErr = s.PublicIndex(context.Background())
	require.NotNil(t, apiErr)
	assert.Equal(t, 500, apiErr.Code)
}
