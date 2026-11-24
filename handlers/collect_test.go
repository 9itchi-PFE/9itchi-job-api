package handlers

import (
	"context"
	"net/http"
	"testing"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/services"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockCollect struct {
	services.CollectService
	req api.SourceRequest
	ran string
}

func (m *mockCollect) ListSources(context.Context) (*api.SourcesResponse, *models.ApiError) {
	return &api.SourcesResponse{Items: []api.SourceResponse{{ID: "s", Company: "Medius"}}, Stats: api.CollectStats{Online: 412}}, nil
}

func (m *mockCollect) CreateSource(_ context.Context, r api.SourceRequest) (*api.SourceResponse, *models.ApiError) {
	m.req = r
	return &api.SourceResponse{ID: "s", Company: r.Company}, nil
}

func (m *mockCollect) UpdateSource(_ context.Context, _ string, r api.SourceRequest) (*api.SourceResponse, *models.ApiError) {
	m.req = r
	return &api.SourceResponse{ID: "s"}, nil
}

func (m *mockCollect) DeleteSource(context.Context, string) *models.ApiError { return nil }

func (m *mockCollect) RunSource(_ context.Context, id string) (*api.SourceResponse, *models.ApiError) {
	m.ran = id
	if id == "busy" {
		return nil, &models.ApiError{Code: http.StatusConflict, Error: assert.AnError}
	}
	return &api.SourceResponse{ID: id, State: "running"}, nil
}

func (m *mockCollect) RunDue(context.Context) (*api.RunDueResponse, *models.ApiError) {
	return &api.RunDueResponse{Started: 2}, nil
}

type mockReview struct {
	services.ReviewService
	q      api.ReviewQuery
	by, id string
	imp    api.ImportPostRequest
	edit   api.EditJobRequest
}

func (m *mockReview) List(_ context.Context, q api.ReviewQuery) (*api.ReviewListResponse, *models.ApiError) {
	m.q = q
	return &api.ReviewListResponse{Items: []api.ReviewItem{}, Counts: api.ReviewCounts{Pending: 3}}, nil
}

func (m *mockReview) Get(_ context.Context, id string) (*api.ReviewJobResponse, *models.ApiError) {
	return &api.ReviewJobResponse{JobResponse: api.JobResponse{ID: id}, Checks: []api.ReviewCheck{{Key: "start_date"}}}, nil
}

func (m *mockReview) Edit(_ context.Context, id string, r api.EditJobRequest) (*api.ReviewJobResponse, *models.ApiError) {
	m.id, m.edit = id, r
	return &api.ReviewJobResponse{JobResponse: api.JobResponse{ID: id}}, nil
}

func (m *mockReview) Publish(_ context.Context, by, id string) (*api.ReviewJobResponse, *models.ApiError) {
	m.by, m.id = by, id
	return &api.ReviewJobResponse{JobResponse: api.JobResponse{ID: id}, ReviewStatus: "published"}, nil
}

func (m *mockReview) Hide(_ context.Context, by, id string) (*api.ReviewJobResponse, *models.ApiError) {
	m.by, m.id = by, id
	return &api.ReviewJobResponse{JobResponse: api.JobResponse{ID: id}, ReviewStatus: "hidden"}, nil
}

func (m *mockReview) ImportPost(_ context.Context, r api.ImportPostRequest) (*api.ReviewJobResponse, *models.ApiError) {
	m.imp = r
	return &api.ReviewJobResponse{JobResponse: api.JobResponse{ID: "j"}, Origin: "link"}, nil
}

func asAdmin(h gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) { c.Set("user_id", "admin-1"); h(c) }
}

func TestSourceHandlers(t *testing.T) {
	m := &mockCollect{}
	w := do(ListSources(m), http.MethodGet, "/admin/sources", "/admin/sources", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"online":412`)

	w = do(CreateSource(m), http.MethodPost, "/admin/sources", "/admin/sources", `{"company":"InstaDeep","careers_url":"https://jobs.eu.lever.co/instadeep","places":["Tunis"]}`)
	assert.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, []string{"Tunis"}, m.req.Places)
	for _, b := range []string{`{}`, `{"company":"X","careers_url":"nope"}`, `{"company":"X","careers_url":"https://x.io","kind":"rss"}`,
		`{"company":"X","careers_url":"https://x.io","every_hours":0.5}`, `{"company":"X","careers_url":"https://x.io","every_hours":1000}`} {
		assert.Equal(t, http.StatusBadRequest, do(CreateSource(m), http.MethodPost, "/admin/sources", "/admin/sources", b).Code, b)
	}
	w = do(UpdateSource(m), http.MethodPatch, "/admin/sources/s", "/admin/sources/:id", `{"company":"X","careers_url":"https://x.io","enabled":false}`)
	assert.Equal(t, http.StatusOK, w.Code)
	require.NotNil(t, m.req.Enabled)
	assert.False(t, *m.req.Enabled)
	assert.Equal(t, http.StatusNoContent, do(DeleteSource(m), http.MethodDelete, "/admin/sources/s", "/admin/sources/:id", "").Code)

	w = do(RunSource(m), http.MethodPost, "/admin/sources/s1/run", "/admin/sources/:id/run", "")
	assert.Equal(t, http.StatusAccepted, w.Code)
	assert.Equal(t, "s1", m.ran)
	assert.Equal(t, http.StatusConflict, do(RunSource(m), http.MethodPost, "/admin/sources/busy/run", "/admin/sources/:id/run", "").Code)
	w = do(RunDueSources(m), http.MethodPost, "/internal/sources/run-due", "/internal/sources/run-due", "")
	assert.Equal(t, http.StatusAccepted, w.Code)
	assert.JSONEq(t, `{"started":2}`, w.Body.String())
}

func TestReviewHandlers(t *testing.T) {
	m := &mockReview{}
	w := do(ListReview(m), http.MethodGet, "/admin/jobs?tab=expired&page=2", "/admin/jobs", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "expired", m.q.Tab)
	assert.Equal(t, http.StatusBadRequest, do(ListReview(m), http.MethodGet, "/admin/jobs?tab=flagged", "/admin/jobs", "").Code)

	w = do(GetReview(m), http.MethodGet, "/admin/jobs/j1", "/admin/jobs/:id", "")
	assert.Contains(t, w.Body.String(), `"checks":[{"key":"start_date","ok":false}]`)

	w = do(asAdmin(PublishJob(m)), http.MethodPost, "/admin/jobs/j1/publish", "/admin/jobs/:id/publish", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []string{"admin-1", "j1"}, []string{m.by, m.id})
	w = do(asAdmin(HideJob(m)), http.MethodPost, "/admin/jobs/j2/hide", "/admin/jobs/:id/hide", "")
	assert.Contains(t, w.Body.String(), `"review_status":"hidden"`)

	w = do(ImportPost(m), http.MethodPost, "/admin/jobs/import", "/admin/jobs/import", `{"url":"https://www.linkedin.com/posts/x","text":"Stage PFE"}`)
	assert.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, "Stage PFE", m.imp.Text)
	for _, b := range []string{`{"text":"t"}`, `{"url":"https://x.io"}`, `{"url":"x","text":"t"}`} {
		assert.Equal(t, http.StatusBadRequest, do(ImportPost(m), http.MethodPost, "/admin/jobs/import", "/admin/jobs/import", b).Code, b)
	}

	w = do(EditReview(m), http.MethodPatch, "/admin/jobs/j1", "/admin/jobs/:id", `{"title":"T","company":"C","work_mode":"remote","starts_on":"2027-02-01"}`)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "remote", m.edit.WorkMode)
	for _, b := range []string{`{"company":"C"}`, `{"title":"T","company":"C","starts_on":"02/2027"}`, `{"title":"T","company":"C","apply_email":"x"}`} {
		assert.Equal(t, http.StatusBadRequest, do(EditReview(m), http.MethodPatch, "/admin/jobs/j1", "/admin/jobs/:id", b).Code, b)
	}
}
