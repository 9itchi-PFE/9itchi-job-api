package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fast makes the retry pause and the in-flight grace short for tests.
func fast(c *Client) *Client {
	c.Backoff = func(int) time.Duration { return 0 }
	c.Grace = 30 * time.Millisecond
	return c
}

func TestTransientFailureIsTriedAgain(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"is_pfe":true,"title":"T"}`))
	}))
	defer srv.Close()
	o, err := fast(New(srv.URL, "key")).ExtractOffer(context.Background(), ExtractRequest{Text: "x"})
	require.NoError(t, err)
	assert.Equal(t, "T", o.Title)
	assert.EqualValues(t, 3, calls.Load())
}

func TestFailureIsGivenBackAfterMaxAttempts(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	_, err := fast(New(srv.URL, "key")).ExtractOffer(context.Background(), ExtractRequest{Text: "x"})
	assert.ErrorIs(t, err, ErrUnavailable)
	assert.True(t, Retryable(err))
	assert.EqualValues(t, maxAttempts, calls.Load())
}

func TestRefusalAndUnreadableReplyAreNotTriedAgain(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{{"refused", http.StatusBadRequest, ""}, {"internal", http.StatusInternalServerError, ""}, {"unreadable", http.StatusOK, "<html>"}} {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		_, err := fast(New(srv.URL, "key")).ExtractOffer(context.Background(), ExtractRequest{Text: "x"})
		srv.Close()
		require.Error(t, err, tc.name)
		assert.EqualValues(t, 1, calls.Load(), tc.name)
		assert.Equal(t, tc.name != "refused", Retryable(err), tc.name)
	}
}

func TestNoRetryWhenTheDeadlineIsNear(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), minRetryWindow/2)
	defer cancel()
	_, err := fast(New(srv.URL, "key")).ExtractOffer(ctx, ExtractRequest{Text: "x"})
	assert.ErrorIs(t, err, ErrUnavailable)
	assert.EqualValues(t, 1, calls.Load())
}

func TestCallInFlightSurvivesTheCallerMovingOn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(50 * time.Millisecond)
		_, _ = w.Write([]byte(`{"is_pfe":true,"title":"T"}`))
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(2*time.Millisecond, cancel)
	c := fast(New(srv.URL, "key"))
	c.Grace = 300 * time.Millisecond
	o, err := c.ExtractOffer(ctx, ExtractRequest{Text: "x"})
	require.NoError(t, err)
	assert.Equal(t, "T", o.Title)
}

func TestNoNewCallForASpentCaller(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := fast(New(srv.URL, "key")).ExtractOffer(ctx, ExtractRequest{Text: "x"})
	assert.ErrorIs(t, err, context.Canceled)
	assert.True(t, Retryable(err))
	assert.Zero(t, calls.Load())
}

func TestCallStopsAfterTheGrace(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := fast(New(srv.URL, "key")).ExtractOffer(ctx, ExtractRequest{Text: "x"})
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.ErrorIs(t, err, ErrUnavailable, "offer readers tell the user to try again later")
	assert.Less(t, time.Since(start), 2*time.Second)
}

func TestBookCutByItsCallerIsUnavailableToo(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := fast(New("http://127.0.0.1:1", "key")).ExtractBook(ctx, BookRequest{})
	assert.ErrorIs(t, err, ErrUnavailable)
	assert.ErrorIs(t, err, context.Canceled)
}

func TestNoRetryOutsideTheBudgetWithoutDeadline(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(150 * time.Millisecond)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := fast(New(srv.URL, "key"))
	c.Budget = 200 * time.Millisecond
	_, err := c.ExtractOffer(context.Background(), ExtractRequest{Text: "x"})
	assert.ErrorIs(t, err, ErrUnavailable)
	assert.EqualValues(t, 1, calls.Load(), "the budget is spent: no retry that nginx would cut")
}

func TestNoRetryAfterASlowFailedAttempt(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(100 * time.Millisecond)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c := fast(New(srv.URL, "key"))
	c.SlowAfter = 50 * time.Millisecond
	_, err := c.ExtractOffer(context.Background(), ExtractRequest{Text: "x"})
	assert.ErrorIs(t, err, ErrUnavailable)
	assert.EqualValues(t, 1, calls.Load())
}
