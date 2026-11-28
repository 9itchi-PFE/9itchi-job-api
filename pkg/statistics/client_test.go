package statistics

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSendPostsUsage(t *testing.T) {
	var path, key string
	var body map[string]int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, key = r.URL.Path, r.Header.Get("x-api-key")
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()

	New(srv.URL, "secret").send("jsearch", 2)
	assert.Equal(t, "/internal/integrations/jsearch/usage", path)
	assert.Equal(t, "secret", key)
	assert.Equal(t, map[string]int64{"amount": 2}, body)
}

func TestDisabledClientIsNoOp(t *testing.T) {
	assert.False(t, New("", "k").Enabled())
	var nilClient *Client
	assert.False(t, nilClient.Enabled())
	nilClient.Report("adzuna", 1) // must not panic
}
