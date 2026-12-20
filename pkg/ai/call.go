package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	// attemptTimeout bounds one call. ai-api walks its provider chain (up to 60 s each) before it answers, so the
	// old 50 s cut calls that were still going: ai-api logged them as "context canceled".
	attemptTimeout = 100 * time.Second
	// maxAttempts is how many times a transient failure (429, 502, 503, 504, connection refused or reset) is tried.
	maxAttempts = 3
	// minRetryWindow: a retry is not started when the caller's deadline leaves less than this after the pause.
	minRetryWindow = 10 * time.Second
	// budgetMargin is added to an attempt's timeout to give a call's total budget (105 s for an offer, behind nginx's 120 s).
	budgetMargin = 5 * time.Second
	// slowAttempt: a failed attempt that took longer is not tried again (a long provider walk ended in an error).
	slowAttempt = 20 * time.Second
	// inflightGrace is how long a call already sent may go on after the caller's context ends (the batch moved on):
	// its answer is usually seconds away and the provider call is paid for.
	inflightGrace = 15 * time.Second
)

// Retryable tells whether a failed call is worth trying again later: ai-api was unavailable or busy, or the caller's
// context ended before an answer. A refusal (bad input) is not.
func Retryable(err error) bool {
	return errors.Is(err, ErrUnavailable) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func (c *Client) backoff(attempt int) time.Duration {
	if c.Backoff != nil {
		return c.Backoff(attempt)
	}
	return time.Duration(attempt) * 2 * time.Second
}

func (c *Client) grace() time.Duration {
	if c.Grace > 0 {
		return c.Grace
	}
	return inflightGrace
}

// budget is the most a call (every attempt and pause) may take: nginx cuts a request at 120 s, so a retry that
// cannot finish before then only ends in a raw 504 for the user. A call with a longer attempt (books) keeps its own.
func (c *Client) budget(timeout time.Duration) time.Duration {
	if c.Budget > 0 {
		return c.Budget
	}
	return timeout + budgetMargin
}

func (c *Client) slowAttempt() time.Duration {
	if c.SlowAfter > 0 {
		return c.SlowAfter
	}
	return slowAttempt
}

// post sends one JSON call to ai-api and decodes the reply into out. Transient failures are tried again with a
// growing pause, within the call's budget; a call that timed out, or whose failed attempt was already slow, is not
// (ai-api is slow, not failed). refused names what a 400/413 means. The request and reply bodies are never logged.
func (c *Client) post(ctx context.Context, path string, in, out any, timeout time.Duration, maxReply int64, refused string) error {
	if c == nil || c.BaseURL == "" {
		return ErrUnavailable
	}
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	start := time.Now()
	budget := c.budget(timeout)
	var last error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		began := time.Now()
		retry, err := c.once(ctx, path, body, out, min(timeout, budget-time.Since(start)), maxReply, refused)
		if err == nil || !retry {
			return err
		}
		last = err
		pause := c.backoff(attempt)
		if attempt == maxAttempts || time.Since(began) > c.slowAttempt() ||
			time.Since(start)+pause+minRetryWindow > budget || remaining(ctx) < pause+minRetryWindow {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pause):
		}
	}
	return last
}

// unavailableOnEnd makes a call cut by its caller's context an ErrUnavailable too (the context error stays
// reachable): callers of offer and book reads tell the user "try again later", not "unreadable". Logo calls do not
// use it: they tell a gave-up caller from an outage.
func unavailableOnEnd(err error) error {
	if (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && !errors.Is(err, ErrUnavailable) {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	return err
}

func remaining(ctx context.Context) time.Duration {
	if d, ok := ctx.Deadline(); ok {
		return time.Until(d)
	}
	return time.Hour
}

// once makes one attempt; retry says whether the failure is transient.
func (c *Client) once(ctx context.Context, path string, body []byte, out any, timeout time.Duration, maxReply int64, refused string) (retry bool, err error) {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(c.grace(), cancel) })
	defer func() { stop(); cancel() }()
	hr, err := http.NewRequestWithContext(cctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("x-api-key", c.APIKey)
	resp, err := c.HTTP.Do(hr)
	if err != nil {
		return c.failed(ctx, cctx, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply))
	if err != nil {
		return c.failed(ctx, cctx, err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge:
		return false, fmt.Errorf("ai-api refused the %s", refused)
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	default:
		return false, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	if err := json.Unmarshal(data, out); err != nil {
		return false, fmt.Errorf("%w: unreadable reply", ErrUnavailable)
	}
	return false, nil
}

// failed classifies a transport error: the caller's context ended (not an outage), the attempt timed out (not
// tried again), or the connection failed (tried again).
func (c *Client) failed(ctx, cctx context.Context, err error) (bool, error) {
	switch {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case cctx.Err() != nil:
		return false, fmt.Errorf("%w: timed out", ErrUnavailable)
	}
	return true, fmt.Errorf("%w: %v", ErrUnavailable, err)
}
