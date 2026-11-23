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

func newSvc(repo *mocks.JobRepository) *jobService {
	return &jobService{repo: repo, now: func() time.Time { return fixedNow }}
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
	res, apiErr := newSvc(repo).ListJobs(context.Background(), "u", api.ListJobsQuery{
		Q: " go ", Sort: "relevance", Page: 3, PageSize: 10, PostedAfter: "2026-05-01", ContractType: "internship",
	})
	require.Nil(t, apiErr)
	assert.Equal(t, 41, res.Total)
	assert.Equal(t, 3, res.Page)
	require.Len(t, res.Items, 1)
	assert.Equal(t, "s", res.Items[0].Snippet)
	assert.Equal(t, "go", repo.Filter.Query)
	assert.True(t, repo.Filter.Relevance)
	assert.Equal(t, 20, repo.Filter.Offset)
	assert.Equal(t, 10, repo.Filter.Limit)
	require.NotNil(t, repo.Filter.PostedAfter)
}

func TestListJobsDefaultsAndErrors(t *testing.T) {
	repo := &mocks.JobRepository{SearchFn: func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) { return nil, 0, nil }}
	res, apiErr := newSvc(repo).ListJobs(context.Background(), "u", api.ListJobsQuery{})
	require.Nil(t, apiErr)
	assert.Equal(t, 1, res.Page)
	assert.Equal(t, 20, res.PageSize)
	assert.NotNil(t, res.Items)

	_, apiErr = newSvc(repo).ListJobs(context.Background(), "u", api.ListJobsQuery{PostedAfter: "nope"})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)

	repo.SearchFn = func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) { return nil, 0, errors.New("x") }
	_, apiErr = newSvc(repo).ListJobs(context.Background(), "u", api.ListJobsQuery{})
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
			res, apiErr := newSvc(&mocks.JobRepository{GetByIDFn: tc.repo}).GetJob(context.Background(), "u", tc.id)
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

func TestRecommendedNotImplemented(t *testing.T) {
	_, apiErr := newSvc(&mocks.JobRepository{}).RecommendedJobs(context.Background(), "u")
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusNotImplemented, apiErr.Code)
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
