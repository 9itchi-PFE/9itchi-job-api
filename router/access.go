package router

import (
	"context"
	"net/http"
	"sync"
	"time"

	"9itchi-job-api/core"
	"9itchi-job-api/utils"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const (
	// accessCacheTTL is how long a user's plan quotas are reused by RequireAccess.
	accessCacheTTL = 30 * time.Second
	// accessTimeout bounds the payments-api call made by RequireAccess.
	accessTimeout = 5 * time.Second

	errSectionNeedsPlan = "this section is part of the subscription"
)

// accessCache keeps each user's quotas for accessCacheTTL, so that every request of a page does not call
// payments-api.
type accessCache struct {
	source core.QuotaSource
	ttl    time.Duration
	now    func() time.Time

	mu      sync.Mutex
	entries map[string]accessEntry
}

type accessEntry struct {
	quotas  map[string]int
	expires time.Time
}

// newAccessCache returns nil without a source (no payments-api wired): RequireAccess then closes nothing.
func newAccessCache(source core.QuotaSource) *accessCache {
	if source == nil {
		return nil
	}
	return &accessCache{source: source, ttl: accessCacheTTL, now: time.Now, entries: map[string]accessEntry{}}
}

func (a *accessCache) quotas(ctx context.Context, userID string) (map[string]int, error) {
	a.mu.Lock()
	e, ok := a.entries[userID]
	a.mu.Unlock()
	if ok && a.now().Before(e.expires) {
		return e.quotas, nil
	}
	q, err := a.source.Quotas(ctx, userID)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	for id, old := range a.entries { // drop expired entries so the map does not grow with every user
		if !a.now().Before(old.expires) {
			delete(a.entries, id)
		}
	}
	a.entries[userID] = accessEntry{quotas: q, expires: a.now().Add(a.ttl)}
	a.mu.Unlock()
	return q, nil
}

// RequireAccess closes a section of the app when the plan quota key is set to 0 (402); any other value or a missing
// key opens it. Admins always pass. No payments-api (nil cache) or payments-api down = nothing closed. Runs after
// AuthMiddleware (reads user_id and role).
func (a *accessCache) RequireAccess(key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetString("role") == "admin" || a == nil {
			c.Next()
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), accessTimeout)
		defer cancel()
		q, err := a.quotas(ctx, c.GetString("user_id"))
		if err != nil {
			utils.Logger.Warn("quotas for the app sections, nothing closed", zap.String("key", key), zap.Error(err))
			c.Next()
			return
		}
		if limit, set := q[key]; set && limit == 0 {
			c.JSON(http.StatusPaymentRequired, gin.H{"error": errSectionNeedsPlan})
			c.Abort()
			return
		}
		c.Next()
	}
}
