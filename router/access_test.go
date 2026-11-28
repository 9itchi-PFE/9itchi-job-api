package router

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"9itchi-job-api/core"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

// fakeQuotas is a func-field fake of core.QuotaSource that counts its calls.
type fakeQuotas struct {
	quotas func(ctx context.Context, userID string) (map[string]int, error)
	calls  int
}

func (f *fakeQuotas) Quotas(ctx context.Context, userID string) (map[string]int, error) {
	f.calls++
	return f.quotas(ctx, userID)
}

func quotasOf(q map[string]int, err error) *fakeQuotas {
	return &fakeQuotas{quotas: func(context.Context, string) (map[string]int, error) { return q, err }}
}

// accessEngine serves GET /books behind RequireAccess(app_books), with the role set as AuthMiddleware would.
func accessEngine(cache *accessCache, role string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/books", func(c *gin.Context) {
		c.Set("user_id", "u1")
		c.Set("role", role)
	}, cache.RequireAccess(core.QuotaAppBooks), func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func get(r *gin.Engine) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/books", nil))
	return w
}

func TestRequireAccess(t *testing.T) {
	closed := get(accessEngine(newAccessCache(quotasOf(map[string]int{"app_books": 0}, nil)), "candidate"))
	assert.Equal(t, http.StatusPaymentRequired, closed.Code, "key at 0 closes the section")
	assert.JSONEq(t, `{"error":"this section is part of the subscription"}`, closed.Body.String())

	for name, q := range map[string]map[string]int{"open": {"app_books": 1}, "unlimited": {"app_books": -1}, "missing": {"app_alerts": 0}, "empty": {}} {
		assert.Equal(t, http.StatusOK, get(accessEngine(newAccessCache(quotasOf(q, nil)), "candidate")).Code, name)
	}
}

func TestRequireAccessAdminBypass(t *testing.T) {
	src := quotasOf(map[string]int{"app_books": 0}, nil)
	assert.Equal(t, http.StatusOK, get(accessEngine(newAccessCache(src), "admin")).Code)
	assert.Zero(t, src.calls, "admins never ask payments-api")
}

func TestRequireAccessPaymentsDown(t *testing.T) {
	assert.Equal(t, http.StatusOK, get(accessEngine(newAccessCache(quotasOf(nil, errors.New("down"))), "candidate")).Code)
	assert.Equal(t, http.StatusOK, get(accessEngine(newAccessCache(nil), "candidate")).Code, "no payments-api wired")
}

func TestRequireAccessCache(t *testing.T) {
	src := quotasOf(map[string]int{"app_books": 0}, nil)
	cache := newAccessCache(src)
	now := time.Now()
	cache.now = func() time.Time { return now }
	r := accessEngine(cache, "candidate")
	get(r)
	get(r)
	assert.Equal(t, 1, src.calls, "reused within the TTL")
	now = now.Add(accessCacheTTL)
	assert.Equal(t, http.StatusPaymentRequired, get(r).Code)
	assert.Equal(t, 2, src.calls, "read again once expired")
}
