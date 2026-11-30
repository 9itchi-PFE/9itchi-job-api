package handlers

import (
	"context"
	"errors"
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

	similarLimit int
	saved        []string
	unsaved      []string
}

func (m *mockJobService) ListJobs(_ context.Context, _ string, q api.ListJobsQuery) (*api.JobListResponse, *models.ApiError) {
	m.listQ = q
	if m.listErr != nil {
		return nil, m.listErr
	}
	return &api.JobListResponse{Items: []api.JobSummaryResponse{{ID: "1", Snippet: "s"}}, Total: 1, Page: 1, PageSize: 20}, nil
}

func (m *mockJobService) ApplyInfo(_ context.Context, id string) (*api.ApplyInfoResponse, *models.ApiError) {
	if id == "missing" {
		return nil, &models.ApiError{Code: 404, Error: assert.AnError}
	}
	return &api.ApplyInfoResponse{ID: id, Title: "T", ApplyEmail: "rh@acme.tn", Open: true}, nil
}

func (m *mockJobService) RecommendedJobs(context.Context, string) (*api.JobListResponse, *models.ApiError) {
	return &api.JobListResponse{Items: []api.JobSummaryResponse{{ID: "j1"}}, Total: 1}, nil
}

func (m *mockJobService) PublicIndex(context.Context) (*api.PublicJobIndexResponse, *models.ApiError) {
	return &api.PublicJobIndexResponse{Items: []api.PublicJobIndexItem{{ID: "j1"}}}, nil
}
func (m *mockJobService) PublicOffers(_ context.Context, q api.PublicOffersQuery) (*api.PublicOffersResponse, *models.ApiError) {
	if q.City == "nowhere" {
		return nil, &models.ApiError{Code: http.StatusNotFound, Error: errors.New("city not found")}
	}
	return &api.PublicOffersResponse{Items: []api.PublicOfferItem{{ID: "j1"}}, Total: 1, Page: q.Page, City: &api.PublicFacet{Slug: q.City}}, nil
}
func (m *mockJobService) PublicJob(_ context.Context, id string) (*api.PublicJobResponse, *models.ApiError) {
	if id == "missing" {
		return nil, &models.ApiError{Code: http.StatusNotFound, Error: errors.New("job not found")}
	}
	return &api.PublicJobResponse{ID: id, Title: "Sujet"}, nil
}

func (m *mockJobService) GetJob(_ context.Context, _ string, id string) (*api.JobResponse, *models.ApiError) {
	if id == "missing" {
		return nil, &models.ApiError{Code: 404, Error: assert.AnError}
	}
	return &api.JobResponse{ID: id, Description: "full"}, nil
}

func (m *mockJobService) Counts(context.Context, string) (*api.JobCountsResponse, *models.ApiError) {
	return &api.JobCountsResponse{Open: 214, ForYou: 38, Saved: 1, NewToday: 6}, nil
}

func (m *mockJobService) Similar(_ context.Context, _, id string, limit int) (*api.JobListResponse, *models.ApiError) {
	m.similarLimit = limit
	if id == "missing" {
		return nil, &models.ApiError{Code: 404, Error: assert.AnError}
	}
	return &api.JobListResponse{Items: []api.JobSummaryResponse{{ID: "2"}}, Total: 1, Page: 1, PageSize: limit}, nil
}

func (m *mockJobService) Save(_ context.Context, _, id string) *models.ApiError {
	m.saved = append(m.saved, id)
	if id == "missing" {
		return &models.ApiError{Code: 404, Error: assert.AnError}
	}
	return nil
}

func (m *mockJobService) Unsave(_ context.Context, _, id string) *models.ApiError {
	m.unsaved = append(m.unsaved, id)
	return nil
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

func TestRecommendedHandler(t *testing.T) {
	w := do(RecommendedJobs(&mockJobService{}), http.MethodGet, "/jobs/recommended", "/jobs/recommended", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"id":"j1"`)
}

func TestPublicJobHandler(t *testing.T) {
	w := do(PublicJob(&mockJobService{}), http.MethodGet, "/public/jobs/j9", "/public/jobs/:id", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "public, max-age=300", w.Header().Get("Cache-Control"))
	assert.Contains(t, w.Body.String(), `"title":"Sujet"`)
	w = do(PublicJob(&mockJobService{}), http.MethodGet, "/public/jobs/missing", "/public/jobs/:id", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestPublicIndexHandler(t *testing.T) {
	w := do(PublicIndex(&mockJobService{}), http.MethodGet, "/public/jobs", "/public/jobs", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "public, max-age=3600", w.Header().Get("Cache-Control"))
	assert.Contains(t, w.Body.String(), `"id":"j1"`)
}

func TestPublicOffersHandler(t *testing.T) {
	w := do(PublicOffers(&mockJobService{}), http.MethodGet, "/public/offers?city=sfax&page=2", "/public/offers", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "public, max-age=600", w.Header().Get("Cache-Control"))
	assert.Contains(t, w.Body.String(), `"page":2`)
	assert.Contains(t, w.Body.String(), `"slug":"sfax"`)
	w = do(PublicOffers(&mockJobService{}), http.MethodGet, "/public/offers?page=x", "/public/offers", "")
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = do(PublicOffers(&mockJobService{}), http.MethodGet, "/public/offers?city=nowhere", "/public/offers", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	w = do(PublicOffers(&mockJobService{}), http.MethodGet, "/public/offers?months=2-5", "/public/offers", "")
	assert.Equal(t, http.StatusBadRequest, w.Code, "an unknown duration range")
	w = do(PublicOffers(&mockJobService{}), http.MethodGet, "/public/offers?sort=random", "/public/offers", "")
	assert.Equal(t, http.StatusBadRequest, w.Code, "an unknown order")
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

func TestListJobsHandlerSprint3Query(t *testing.T) {
	m := &mockJobService{}
	w := do(ListJobs(m), http.MethodGet, "/jobs?tab=for_you&skill=C%2B%2B&skill=Linux&sort=match&topic=web&duration_months=6&start_month=2027-02&work_mode=remote", "/jobs", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "for_you", m.listQ.Tab)
	assert.Equal(t, []string{"C++", "Linux"}, m.listQ.Skill)
	assert.Equal(t, "match", m.listQ.Sort)
	assert.Equal(t, 6, m.listQ.DurationMonths)

	for _, q := range []string{"tab=mine", "topic=ai", "duration_months=13", "start_month=2027-13", "work_mode=x", "book_id=abc", "sort=closest"} {
		w := do(ListJobs(&mockJobService{}), http.MethodGet, "/jobs?"+q, "/jobs", "")
		assert.Equal(t, http.StatusBadRequest, w.Code, q)
	}
}

func TestJobCountsHandler(t *testing.T) {
	w := do(JobCounts(&mockJobService{}), http.MethodGet, "/jobs/counts", "/jobs/counts", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"open":214,"for_you":38,"saved":1,"new_today":6}`, w.Body.String())
}

func TestSimilarJobsHandler(t *testing.T) {
	m := &mockJobService{}
	w := do(SimilarJobs(m), http.MethodGet, "/jobs/abc/similar?limit=4", "/jobs/:id/similar", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 4, m.similarLimit)

	w = do(SimilarJobs(m), http.MethodGet, "/jobs/abc/similar?limit=40", "/jobs/:id/similar", "")
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = do(SimilarJobs(m), http.MethodGet, "/jobs/missing/similar", "/jobs/:id/similar", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestSaveJobHandlers(t *testing.T) {
	m := &mockJobService{}
	w := do(SaveJob(m), http.MethodPut, "/jobs/abc/save", "/jobs/:id/save", "")
	assert.Equal(t, http.StatusNoContent, w.Code)
	w = do(SaveJob(m), http.MethodPut, "/jobs/missing/save", "/jobs/:id/save", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), `"error"`)
	w = do(UnsaveJob(m), http.MethodDelete, "/jobs/abc/save", "/jobs/:id/save", "")
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, []string{"abc", "missing"}, m.saved)
	assert.Equal(t, []string{"abc"}, m.unsaved)
}

func TestApplyInfoHandler(t *testing.T) {
	w := do(ApplyInfo(&mockJobService{}), http.MethodGet, "/internal/jobs/j1", "/internal/jobs/:id", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"id":"j1","title":"T","company":"","location":"","description":"","apply_email":"rh@acme.tn","closes_on":"","open":true}`, w.Body.String())

	w = do(ApplyInfo(&mockJobService{}), http.MethodGet, "/internal/jobs/missing", "/internal/jobs/:id", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}
