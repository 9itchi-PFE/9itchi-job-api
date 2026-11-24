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

type mockPrefs struct {
	user  string
	saved api.Preferences
	err   *models.ApiError
}

func (m *mockPrefs) Get(_ context.Context, u string) (*api.PreferencesResponse, *models.ApiError) {
	m.user = u
	return &api.PreferencesResponse{Unanswered: 8}, m.err
}

func (m *mockPrefs) Save(_ context.Context, u string, p api.Preferences) (*api.PreferencesResponse, *models.ApiError) {
	m.user, m.saved = u, p
	if m.err != nil {
		return nil, m.err
	}
	return &api.PreferencesResponse{Preferences: p}, nil
}

func (m *mockPrefs) Preview(_ context.Context, p api.Preferences) (*api.PreferencesPreview, *models.ApiError) {
	return &api.PreferencesPreview{Count: 43}, nil
}

func prefsCall(h gin.HandlerFunc, method, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, "/preferences", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("user_id", "u1")
	h(c)
	return w
}

func TestPreferencesHandlers(t *testing.T) {
	m := &mockPrefs{}
	w := prefsCall(GetPreferences(m), http.MethodGet, "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "u1", m.user)
	assert.Contains(t, w.Body.String(), `"unanswered":8`)

	w = prefsCall(SavePreferences(m), http.MethodPut, `{"topics":["web"],"work_modes":["hybrid","remote"],"start_month":"2027-02","durations":[3,6]}`)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []string{"hybrid", "remote"}, m.saved.WorkModes)
	assert.Equal(t, []int{3, 6}, m.saved.Durations)

	for _, bad := range []string{`{bad`, `{"work_modes":["moon"]}`, `{"start_month":"02/2027"}`, `{"durations":[13]}`, `{"durations":[0]}`,
		`{"skills":["` + strings.Repeat("x", 51) + `"]}`} {
		assert.Equal(t, http.StatusBadRequest, prefsCall(SavePreferences(m), http.MethodPut, bad).Code, bad)
		assert.Equal(t, http.StatusBadRequest, prefsCall(PreviewPreferences(m), http.MethodPost, bad).Code, bad)
	}

	w = prefsCall(PreviewPreferences(m), http.MethodPost, `{"skills":["Go"]}`)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"count":43`)

	m.err = &models.ApiError{Code: http.StatusInternalServerError, Error: assert.AnError}
	assert.Equal(t, http.StatusInternalServerError, prefsCall(SavePreferences(m), http.MethodPut, `{}`).Code)
}
