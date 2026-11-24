package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractOffer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/ai/jobs/extract", r.URL.Path)
		assert.Equal(t, "key", r.Header.Get("x-api-key"))
		var req ExtractRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&req))
		switch req.Text {
		case "bad":
			w.WriteHeader(http.StatusBadRequest)
		case "down":
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			_, _ = w.Write([]byte(`{"is_pfe":true,"title":"T","stipend_tnd":800,"skills":["Go"]}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL+"/", "key")
	o, err := c.ExtractOffer(context.Background(), ExtractRequest{Text: "Stage PFE", Company: "Acme"})
	require.NoError(t, err)
	assert.True(t, o.IsPFE)
	assert.Equal(t, 800, *o.StipendTND)

	_, err = c.ExtractOffer(context.Background(), ExtractRequest{Text: "bad"})
	assert.Error(t, err)
	assert.False(t, errors.Is(err, ErrUnavailable))
	_, err = c.ExtractOffer(context.Background(), ExtractRequest{Text: "down"})
	assert.True(t, errors.Is(err, ErrUnavailable))
	_, err = New("", "k").ExtractOffer(context.Background(), ExtractRequest{Text: "x"})
	assert.True(t, errors.Is(err, ErrUnavailable))
}
