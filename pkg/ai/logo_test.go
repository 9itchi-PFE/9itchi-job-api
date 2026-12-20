package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogoCalls(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "key", r.Header.Get("x-api-key"))
		var req LogoCheckRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		assert.Equal(t, "image/png", req.Image.MediaType)
		assert.Equal(t, "iVBO", req.Image.Data[:4])
		switch {
		case req.Company == "down":
			w.WriteHeader(http.StatusServiceUnavailable)
		case req.Company == "bad":
			w.WriteHeader(http.StatusBadRequest)
		case r.URL.Path == "/ai/logos/locate":
			_, _ = w.Write([]byte(`{"found":true,"box":[10,20,300,140]}`))
		case r.URL.Path == "/ai/logos/check":
			assert.Equal(t, "acme.tn", req.Domain)
			_, _ = w.Write([]byte(`{"match":true}`))
		}
	}))
	defer srv.Close()
	c := fast(New(srv.URL, "key"))
	img := PNGImage([]byte("\x89PNG\r\n\x1a\n"))
	box, err := c.LocateLogo(context.Background(), LogoLocateRequest{Company: "Acme", Image: img})
	require.NoError(t, err)
	assert.True(t, box.Found)
	assert.Equal(t, [4]int{10, 20, 300, 140}, box.Box)
	ok, err := c.CheckLogo(context.Background(), LogoCheckRequest{Company: "Acme", Domain: "acme.tn", Image: img})
	require.NoError(t, err)
	assert.True(t, ok)

	_, err = c.CheckLogo(context.Background(), LogoCheckRequest{Company: "down", Domain: "acme.tn", Image: img})
	assert.True(t, errors.Is(err, ErrUnavailable))
	_, err = c.LocateLogo(context.Background(), LogoLocateRequest{Company: "bad", Image: img})
	assert.Error(t, err)
	assert.False(t, errors.Is(err, ErrUnavailable))
	_, err = New("", "k").CheckLogo(context.Background(), LogoCheckRequest{})
	assert.True(t, errors.Is(err, ErrUnavailable))
}

func TestLogoCallCancelledIsNoOutage(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := fast(New(srv.URL, "key")).CheckLogo(ctx, LogoCheckRequest{Company: "Acme"})
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.False(t, errors.Is(err, ErrUnavailable))
}
