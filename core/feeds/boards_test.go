package feeds

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubBoard struct{ cfg BoardConfig }

func (b stubBoard) Fetch(_ context.Context, cursor int) (BoardResult, error) {
	return BoardResult{Postings: []Posting{{Title: b.cfg.Queries[0]}}, Next: cursor + 1, Calls: 1}, nil
}

func TestBoardSet(t *testing.T) {
	saved := Boards
	t.Cleanup(func() { Boards = saved })
	Boards = map[string]func(BoardConfig, *Reader) Board{
		RemoteOK: func(c BoardConfig, _ *Reader) Board { return stubBoard{cfg: c} },
		Adzuna: func(c BoardConfig, _ *Reader) Board {
			if c.Key == "" {
				return nil
			}
			return stubBoard{cfg: c}
		},
	}
	set := NewBoardSet(map[string]BoardConfig{RemoteOK: {Queries: []string{"stage"}}}, NewReader("test"))
	assert.True(t, set.Enabled(RemoteOK))
	assert.False(t, set.Enabled(Adzuna), "a keyed board without its key is disabled")
	assert.False(t, set.Enabled(Keejob), "not built")

	res, err := set.Fetch(context.Background(), RemoteOK, 2, nil)
	require.NoError(t, err)
	assert.Equal(t, BoardResult{Postings: []Posting{{Title: "stage"}}, Next: 3, Calls: 1}, res)
	_, err = set.Fetch(context.Background(), Adzuna, 0, nil)
	assert.Error(t, err)
	assert.True(t, IsBoard(Careerjet))
	assert.False(t, IsBoard(Lever))
}

func TestStatusError(t *testing.T) {
	for code, want := range map[int][2]bool{
		http.StatusUnauthorized:    {true, false},
		http.StatusPaymentRequired: {true, false},
		http.StatusForbidden:       {true, false},
		http.StatusTooManyRequests: {false, true},
		http.StatusNotFound:        {false, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		_, err := NewReader("test").get(context.Background(), srv.URL)
		srv.Close()
		var se *StatusError
		require.True(t, errors.As(err, &se), "code %d", code)
		assert.Equal(t, code, se.Code)
		assert.Equal(t, want[0], errors.Is(err, ErrAuth), "code %d", code)
		assert.Equal(t, want[1], errors.Is(err, ErrRateLimited), "code %d", code)
	}
}

func TestBoardSetExtraQueries(t *testing.T) {
	saved := Boards
	t.Cleanup(func() { Boards = saved })
	var got []string
	Boards = map[string]func(BoardConfig, *Reader) Board{
		Adzuna: func(c BoardConfig, _ *Reader) Board { got = c.Queries; return stubBoard{cfg: c} },
	}
	set := NewBoardSet(map[string]BoardConfig{Adzuna: {Key: "k", Queries: []string{"stage", "PFE"}}}, NewReader("test"))
	_, err := set.Fetch(context.Background(), Adzuna, 0, []string{"react", "pfe", " ", "data"})
	require.NoError(t, err)
	assert.Equal(t, []string{"stage", "PFE", "react", "data"}, got, "configured first, then new students' terms")
	_, err = set.Fetch(context.Background(), Adzuna, 0, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"stage", "PFE", "react", "data"}, got, "no extra: the board built at start is used")
}
