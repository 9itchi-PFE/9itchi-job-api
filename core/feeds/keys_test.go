package feeds

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSplitKeys(t *testing.T) {
	assert.Equal(t, []string{"a", "b"}, splitKeys(" a, ,b,a "))
	assert.Empty(t, splitKeys(""))
}

func TestKeyRingTakesTurnsAndRestsRefusedKeys(t *testing.T) {
	r := &keyRing{resting: map[string]time.Time{}}
	now := time.Now()
	keys := []string{"a", "b", "c"}
	assert.Equal(t, []string{"a", "b", "c"}, r.order(keys, now))
	assert.Equal(t, []string{"b", "c", "a"}, r.order(keys, now))
	r.rest("c", now.Add(time.Hour))
	assert.Equal(t, []string{"a", "b", "c"}, r.order(keys, now), "a resting key comes last")
	assert.Equal(t, []string{"a", "b", "c"}, r.order(keys, now.Add(2*time.Hour)), "rested: back in turn")
}

func TestKeyedBoardTakesTheAdminKeysInTurn(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := r.Header.Get("X-RapidAPI-Key")
		seen = append(seen, k)
		switch k {
		case "spent":
			w.WriteHeader(http.StatusTooManyRequests)
		case "env-key", "good":
			_, _ = w.Write([]byte(`{"data":[]}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer srv.Close()
	r := NewReader("test")
	r.JSearchBase = srv.URL
	admin := ""
	cfg := BoardConfig{Key: "env-key", Token: func() string { return admin }, Queries: []string{"stage"}, Countries: []string{"fr"}}
	b := newJSearch(cfg, r)
	require.NotNil(t, b)

	res, err := b.Fetch(context.Background(), 0)
	require.NoError(t, err)
	assert.Equal(t, "env-key", res.Key, "no admin key: the env one")

	admin = "spent, good"
	for range 2 { // turns alternate: within two runs the refused key was tried
		res, err = b.Fetch(context.Background(), 0)
		require.NoError(t, err, "one key refused, the next one serves: no pause")
		assert.Equal(t, 1, res.Calls)
		assert.Equal(t, "good", res.Key)
	}
	seen = nil
	_, err = b.Fetch(context.Background(), 0)
	require.NoError(t, err)
	assert.Equal(t, []string{"good"}, seen, "the refused key rests, the next run skips it")

	admin = "bad1,bad2"
	res, err = b.Fetch(context.Background(), 0)
	assert.True(t, errors.Is(err, ErrAuth), "every key refused: the source pauses")
	assert.Equal(t, 1, res.Calls)
	assert.NotContains(t, err.Error(), "bad")
}

func TestKeyedBoardWaitsForAnAdminKey(t *testing.T) {
	r := NewReader("test")
	cfg := BoardConfig{Token: func() string { return "" }, Queries: []string{"stage"}, Countries: []string{"fr"}}
	b := newTheirStack(cfg, r)
	require.NotNil(t, b, "an admin may set a key later")
	res, err := b.Fetch(context.Background(), 0)
	assert.True(t, errors.Is(err, ErrNoKey))
	assert.False(t, errors.Is(err, ErrAuth), "no key is not a refused key: no 24 h pause")
	assert.Zero(t, res.Calls, "no key: no call")
	set := NewBoardSet(map[string]BoardConfig{TheirStack: cfg}, r)
	assert.False(t, set.Enabled(TheirStack), "RunDue skips a keyed board without a key")
	assert.Nil(t, newTheirStack(BoardConfig{Queries: cfg.Queries, Countries: cfg.Countries}, r), "neither key nor tracker: disabled")
}
