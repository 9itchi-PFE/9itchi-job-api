package handlers

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"

	"github.com/stretchr/testify/assert"
)

type mockAutoPublish struct {
	started bool
	err     *models.ApiError
}

func (m *mockAutoPublish) Start(context.Context) (*api.AutoPublishStarted, *models.ApiError) {
	if m.err != nil {
		return nil, m.err
	}
	return &api.AutoPublishStarted{Started: m.started}, nil
}

func (m *mockAutoPublish) Progress() api.AutoPublishProgress {
	at := time.Date(2026, 11, 28, 3, 0, 0, 0, time.UTC)
	return api.AutoPublishProgress{Running: true, StartedAt: &at, BooksPublished: 2, TopicsPublished: 30, TopicsLeft: 5, OffersPublished: 4,
		Retried: 1, Errors: 0}
}

func TestAutoPublishHandlers(t *testing.T) {
	for _, path := range []string{"/admin/books/auto-publish", "/internal/books/auto-publish"} {
		w := do(StartAutoPublish(&mockAutoPublish{started: true}), http.MethodPost, path, path, "")
		assert.Equal(t, http.StatusAccepted, w.Code)
		assert.JSONEq(t, `{"started":true}`, w.Body.String())
	}
	w := do(StartAutoPublish(&mockAutoPublish{}), http.MethodPost, "/admin/books/auto-publish", "/admin/books/auto-publish", "")
	assert.Equal(t, http.StatusAccepted, w.Code)
	assert.JSONEq(t, `{"started":false}`, w.Body.String(), "a run is going on")

	w = do(StartAutoPublish(&mockAutoPublish{err: &models.ApiError{Code: http.StatusInternalServerError, Error: errors.New("internal error")}}),
		http.MethodPost, "/admin/books/auto-publish", "/admin/books/auto-publish", "")
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), `"error"`)

	w = do(AutoPublishProgress(&mockAutoPublish{}), http.MethodGet, "/admin/books/auto-publish", "/admin/books/auto-publish", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"running":true,"started_at":"2026-11-28T03:00:00Z","finished_at":null,"books_published":2,"topics_published":30,
		"topics_left":5,"offers_published":4,"retried":1,"errors":0}`, w.Body.String())
}
