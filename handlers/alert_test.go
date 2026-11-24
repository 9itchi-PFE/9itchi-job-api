package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

type mockAlerts struct{ err *models.ApiError }

func (m *mockAlerts) SendClosing(context.Context) (*api.AlertsResponse, *models.ApiError) {
	if m.err != nil {
		return nil, m.err
	}
	return &api.AlertsResponse{Sent: 2, Failed: 1}, nil
}

func (m *mockAlerts) SendMatches(context.Context) (*api.AlertsResponse, *models.ApiError) {
	if m.err != nil {
		return nil, m.err
	}
	return &api.AlertsResponse{Sent: 5}, nil
}

func alertCall(h gin.HandlerFunc) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/internal/alerts", nil)
	h(c)
	return w
}

func TestSendAlerts(t *testing.T) {
	svc := &mockAlerts{}
	w := alertCall(SendClosingAlerts(svc))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"sent":2,"failed":1}`, w.Body.String())
	w = alertCall(SendMatchAlerts(svc))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"sent":5,"failed":0}`, w.Body.String())

	svc.err = &models.ApiError{Code: http.StatusInternalServerError, Error: errors.New("internal server error")}
	for _, h := range []gin.HandlerFunc{SendClosingAlerts(svc), SendMatchAlerts(svc)} {
		w = alertCall(h)
		assert.Equal(t, http.StatusInternalServerError, w.Code)
		assert.Contains(t, w.Body.String(), `"error":"internal server error"`)
	}
}
