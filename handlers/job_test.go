package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

type mockJobService struct {
	listQ    api.ListJobsQuery
	listErr  *models.ApiError
	ingest   api.IngestJobsRequest
	days     int
	cleanErr *models.ApiError
}

func (m *mockJobService) ListJobs(_ context.Context, _ string, q api.ListJobsQuery) (*api.JobListResponse, *models.ApiError) {
	m.listQ = q
	if m.listErr != nil {
		return nil, m.listErr
	}
	return &api.JobListResponse{Items: []api.JobSummaryResponse{{ID: "1", Snippet: "s"}}, Total: 1, Page: 1, PageSize: 20}, nil
}

func (m *mockJobService) RecommendedJobs(context.Context, string) (*api.JobListResponse, *models.ApiError) {
	return nil, models.NotImplemented()
}

func (m *mockJobService) GetJob(_ context.Context, _ string, id string) (*api.JobResponse, *models.ApiError) {
	if id == "missing" {
		return nil, &models.ApiError{Code: 404, Error: assert.AnError}
	}
	return &api.JobResponse{ID: id, Description: "full"}, nil
}

func (m *mockJobService) IngestJobs(_ context.Context, r api.IngestJobsRequest) (*api.IngestJobsResponse, *models.ApiError) {
	m.ingest = r
	return &api.IngestJobsResponse{Received: len(r.Jobs), Errors: []api.IngestError{}}, nil
}

func (m *mockJobService) CleanupExpired(_ context.Context, d int) (*api.CleanupExpiredResponse, *models.ApiError) {
	m.days = d
	if m.cleanErr != nil {
		return nil, m.cleanErr
	}
	return &api.CleanupExpiredResponse{Deleted: 2}, nil
}

func do(h gin.HandlerFunc, method, target, path, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Handle(method, path, h)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	return w
}

func TestListJobsHandler(t *testing.T) {
	m := &mockJobService{}
	w := do(ListJobs(m), http.MethodGet, "/jobs?q=go&sort=relevance&contract_type=internship&page=2&page_size=5", "/jobs", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "go", m.listQ.Q)
	assert.Equal(t, 2, m.listQ.Page)
	assert.Contains(t, w.Body.String(), `"snippet":"s"`)
	assert.NotContains(t, w.Body.String(), "description")
}

func TestListJobsHandlerBadQuery(t *testing.T) {
	for _, q := range []string{"sort=random", "contract_type=x", "page_size=500", "posted_after=2026-13-45", "page=0x"} {
		w := do(ListJobs(&mockJobService{}), http.MethodGet, "/jobs?"+q, "/jobs", "")
		assert.Equal(t, http.StatusBadRequest, w.Code, q)
		assert.Contains(t, w.Body.String(), `"error"`)
	}
}

func TestGetJobHandler(t *testing.T) {
	w := do(GetJob(&mockJobService{}), http.MethodGet, "/jobs/abc", "/jobs/:id", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"description":"full"`)

	w = do(GetJob(&mockJobService{}), http.MethodGet, "/jobs/missing", "/jobs/:id", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestRecommendedNotImplementedHandler(t *testing.T) {
	w := do(RecommendedJobs(&mockJobService{}), http.MethodGet, "/jobs/recommended", "/jobs/recommended", "")
	assert.Equal(t, http.StatusNotImplemented, w.Code)
}

func TestIngestJobsHandler(t *testing.T) {
	m := &mockJobService{}
	body := `{"source":"jobbot","jobs":[{"title":"T","company":"C","source_url":"https://x.io"}]}`
	w := do(IngestJobs(m), http.MethodPost, "/internal/jobs/ingest", "/internal/jobs/ingest", body)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "jobbot", m.ingest.Source)
	assert.JSONEq(t, `{"received":1,"inserted":0,"updated":0,"rejected":0,"errors":[]}`, w.Body.String())
}

func TestIngestJobsHandlerBadBody(t *testing.T) {
	for _, body := range []string{``, `{`, `{"jobs":[]}`, `{"source":"s"}`} {
		w := do(IngestJobs(&mockJobService{}), http.MethodPost, "/internal/jobs/ingest", "/internal/jobs/ingest", body)
		assert.Equal(t, http.StatusBadRequest, w.Code, body)
	}
}

func TestCleanupExpiredHandler(t *testing.T) {
	m := &mockJobService{}
	w := do(CleanupExpired(m), http.MethodDelete, "/internal/jobs/expired?older_than_days=30", "/internal/jobs/expired", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 30, m.days)
	assert.JSONEq(t, `{"deleted":2}`, w.Body.String())

	w = do(CleanupExpired(&mockJobService{}), http.MethodDelete, "/internal/jobs/expired?older_than_days=abc", "/internal/jobs/expired", "")
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = do(CleanupExpired(&mockJobService{cleanErr: &models.ApiError{Code: 400, Error: assert.AnError}}), http.MethodDelete,
		"/internal/jobs/expired?older_than_days=1", "/internal/jobs/expired", "")
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestListJobsHandlerPFEFilters(t *testing.T) {
	m := &mockJobService{}
	w := do(ListJobs(m), http.MethodGet, "/jobs?paid=true&flexible=true&easy_apply=1&pair_ok=true&include_closed=true", "/jobs", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.True(t, m.listQ.Paid)
	assert.True(t, m.listQ.Flexible)
	assert.True(t, m.listQ.EasyApply)
	assert.True(t, m.listQ.PairOK)
	assert.True(t, m.listQ.IncludeClosed)

	w = do(ListJobs(&mockJobService{}), http.MethodGet, "/jobs?paid=maybe", "/jobs", "")
	assert.Equal(t, http.StatusBadRequest, w.Code)
}
