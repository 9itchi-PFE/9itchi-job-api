package router

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"9itchi-job-api/core"
	"9itchi-job-api/pkg/payments"
	"9itchi-job-api/services"
	"9itchi-job-api/utils"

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

// planRouter is the real route table with payments-api answering quotas for every student. Services are nil: a
// route RequireAccess lets through fails in its handler (recovered, never 402), a closed one answers 402.
func planRouter(t *testing.T, quotas map[string]int) *gin.Engine {
	t.Setenv("ITCHI_SECRET_KEY", strings.Repeat("s", 32))
	t.Setenv("ITCHI_ENCRYPTION_KEY", strings.Repeat("e", 32))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"quotas": quotas})
	}))
	t.Cleanup(srv.Close)
	gin.SetMode(gin.TestMode)
	return InitializeRouter(&services.Services{Clients: &services.Clients{Payments: payments.New(srv.URL, "k")}})
}

func routeCode(t *testing.T, r *gin.Engine, method, path string) int {
	req := httptest.NewRequest(method, path, strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+tokenFor(t, "candidate", utils.TokenAccess))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

func TestClosedSectionsShowReadsOnly(t *testing.T) {
	r := planRouter(t, map[string]int{"app_books": 0, "app_alerts": 0})
	id := "00000000-0000-0000-0000-000000000001"
	for _, path := range []string{"/books", "/books/" + id, "/preferences"} {
		assert.NotEqual(t, http.StatusPaymentRequired, routeCode(t, r, http.MethodGet, path), "GET %s stays open", path)
	}
	for _, rt := range [][2]string{{http.MethodGet, "/books/" + id + "/pdf"}, {http.MethodPut, "/preferences"}, {http.MethodPost, "/preferences/preview"}} {
		assert.Equal(t, http.StatusPaymentRequired, routeCode(t, r, rt[0], rt[1]), "%s %s is an action", rt[0], rt[1])
	}
}
