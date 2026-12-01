package services

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"9itchi-job-api/core/feeds"
	"9itchi-job-api/models/db"
	"9itchi-job-api/repositories"
	"9itchi-job-api/services/mocks"
	"9itchi-job-api/utils"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var remoteOK = &db.Source{ID: sourceID, Company: "Remote OK", CareersURL: "https://remoteok.com", Kind: feeds.RemoteOK, Cursor: 3,
	Places: []string{"tunisia", "tunis", "remote", "worldwide", "anywhere"}}

func TestCollectBoard(t *testing.T) {
	recent, old := fixedNow.Add(-48*time.Hour), fixedNow.Add(-60*24*time.Hour)
	boards := &fakeBoards{FetchFn: func(_ context.Context, kind string, cursor int) (feeds.BoardResult, error) {
		assert.Equal(t, feeds.RemoteOK, kind)
		assert.Equal(t, 3, cursor, "a board starts where the last run stopped")
		return feeds.BoardResult{Next: 4, Calls: 1, Key: "key-a", Postings: []feeds.Posting{
			{Title: "Stage PFE React", Company: "Acme", Location: "Remote", URL: "https://b.example/1", Source: "Indeed", PostedAt: &recent,
				Remote: true},
			{Title: "Backend Developer", Contract: "Internship", Company: "Beta", Location: "Tunis", URL: "https://b.example/2"},
			{Title: "Senior Data Intern Lead", Company: "Acme", URL: "https://b.example/3"},
			{Title: "Stage data", Company: "Gamma", Location: "Paris", URL: "https://b.example/4"},
			{Title: "Stage ancien", Company: "Gamma", URL: "https://b.example/5", PostedAt: &old},
			{Title: "Stage sans entreprise", URL: "https://b.example/6"},
		}}, nil
	}}
	jobs := &mocks.JobRepository{
		KnownURLsFn: func(_ context.Context, urls []string) (map[string]bool, error) {
			assert.Equal(t, []string{"https://b.example/1", "https://b.example/2", "https://b.example/3", "https://b.example/6"}, urls, "prefiltered before any lookup")
			return map[string]bool{}, nil
		},
		GetByHashFn: func(_ context.Context, hash string) (*db.Job, error) {
			if hash == JobHash("Backend Developer", "Beta", "Tunis") {
				return &db.Job{ID: jobID}, nil
			}
			return nil, repositories.ErrNotFound
		},
		UpsertFn: func(context.Context, *db.Job) (bool, bool, error) { return true, false, nil },
	}
	sources := &mocks.SourceRepository{GetByIDFn: func(context.Context, string) (*db.Source, error) { return remoteOK, nil }}
	svc := newCollect(sources, jobs, &fakeReader{}, &fakeExtractor{})
	svc.boards = boards
	used := map[string]int64{}
	svc.usage = func(p string, n int64, key string) { used[p+"|"+key] += n }
	svc.terms = &mocks.PreferencesRepository{TopTermsFn: func(_ context.Context, limit int) ([]string, error) {
		assert.Equal(t, maxStudentTerms, limit)
		return []string{"react", "data"}, nil
	}}
	_, apiErr := svc.RunSource(context.Background(), sourceID)
	require.Nil(t, apiErr)

	require.Len(t, jobs.Upserted, 2, "same offer elsewhere, out of place, too old or without company: left out; senior offers stay")
	j := jobs.Upserted[0]
	assert.Equal(t, "Acme", j.Company, "the offer's company, not the board's")
	assert.Equal(t, "Indeed", j.Source, "where the aggregator found it")
	assert.Equal(t, db.OriginBoard, j.Origin)
	assert.Equal(t, []string{"react", "data"}, boards.Extra, "the students' terms are searched too")
	assert.Equal(t, db.ReviewPending, j.ReviewStatus)
	assert.Equal(t, "remote", *j.WorkMode)
	require.Len(t, sources.Results, 1)
	assert.Equal(t, db.RunResult{State: db.SourceOK, Found: 6, Inserted: 2, Cursor: 4, Calls: 1}, sources.Results[0])
	assert.Equal(t, 1, sources.Runs[0].Duplicates)
	assert.Equal(t, map[string]int64{feeds.RemoteOK + "|key-a": 1}, used, "the paid calls reach the credit tracker with their key")
}

func TestCollectBoardCursorWraps(t *testing.T) {
	for next, want := range map[int]int{0: 0, -1: 0, 9: 9} {
		boards := &fakeBoards{FetchFn: func(context.Context, string, int) (feeds.BoardResult, error) {
			return feeds.BoardResult{Next: next}, nil
		}}
		sources := &mocks.SourceRepository{GetByIDFn: func(context.Context, string) (*db.Source, error) { return remoteOK, nil }}
		svc := newCollect(sources, &mocks.JobRepository{}, &fakeReader{}, &fakeExtractor{})
		svc.boards = boards
		_, apiErr := svc.RunSource(context.Background(), sourceID)
		require.Nil(t, apiErr)
		assert.Equal(t, want, sources.Results[0].Cursor, "next %d", next)
	}
}

func TestCollectBreaker(t *testing.T) {
	at := func(d time.Duration) *time.Time {
		v := fixedNow.Add(d)
		return &v
	}
	refused := "Accès refusé : vérifier la clé ou les droits"
	for _, tc := range []struct {
		name      string
		err       error
		fails     int
		wantFails int
		wantUntil *time.Time
		wantMsg   string
	}{
		{"refused key: a day", &feeds.StatusError{Host: "x", Code: http.StatusUnauthorized}, 0, 1, at(24 * time.Hour), refused},
		{"quota exhausted: a day", &feeds.StatusError{Host: "x", Code: http.StatusPaymentRequired}, 2, 3, at(24 * time.Hour), refused},
		{"rate limited: backoff", &feeds.StatusError{Host: "x", Code: http.StatusTooManyRequests}, 0, 1, at(2 * time.Hour), "Trop d'appels : reprise plus tard"},
		{"third failure: 8 hours", errors.New("fetch x: connection refused"), 2, 3, at(8 * time.Hour), "Erreur : fetch x: connection refused"},
		{"backoff capped at a day", &feeds.StatusError{Host: "x", Code: http.StatusNotFound}, 6, 7, at(24 * time.Hour), "Erreur : page changée"},
		{"success resets", nil, 4, 0, nil, ""},
	} {
		src := *remoteOK
		src.FailCount = tc.fails
		boards := &fakeBoards{FetchFn: func(context.Context, string, int) (feeds.BoardResult, error) {
			if tc.err != nil {
				return feeds.BoardResult{Calls: 1}, tc.err
			}
			return feeds.BoardResult{Next: 5, Calls: 1}, nil
		}}
		sources := &mocks.SourceRepository{GetByIDFn: func(context.Context, string) (*db.Source, error) { return &src, nil }}
		svc := newCollect(sources, &mocks.JobRepository{}, &fakeReader{}, &fakeExtractor{})
		svc.boards = boards
		_, apiErr := svc.RunSource(context.Background(), sourceID)
		require.Nil(t, apiErr, tc.name)
		got := sources.Results[0]
		assert.Equal(t, tc.wantFails, got.FailCount, tc.name)
		assert.Equal(t, tc.wantUntil, got.BlockedUntil, tc.name)
		assert.Equal(t, tc.wantMsg, got.Error, tc.name)
		assert.Equal(t, 1, got.Calls, "%s: calls count even when the run fails", tc.name)
		if tc.err != nil {
			assert.Equal(t, 3, got.Cursor, "%s: a failed run starts again from the same page", tc.name)
		}
	}
}

func TestRunDueBoards(t *testing.T) {
	site := *medius
	site.ID = "aaaaaaaa-0000-4000-8000-000000000001"
	board, off := *remoteOK, *remoteOK
	board.ID, off.ID, off.Kind = "aaaaaaaa-0000-4000-8000-000000000002", "aaaaaaaa-0000-4000-8000-000000000003", feeds.Adzuna
	claimed := []string{}
	sources := &mocks.SourceRepository{
		DueFn: func(context.Context, time.Time) ([]*db.Source, error) { return []*db.Source{&site, &board, &off}, nil },
		ClaimFn: func(_ context.Context, id string) (bool, error) {
			claimed = append(claimed, id)
			return true, nil
		},
	}
	svc := newCollect(sources, &mocks.JobRepository{}, &fakeReader{}, &fakeExtractor{})
	svc.boards = &fakeBoards{
		EnabledFn: func(kind string) bool { return kind == feeds.RemoteOK },
		FetchFn:   func(context.Context, string, int) (feeds.BoardResult, error) { return feeds.BoardResult{Next: 1}, nil },
	}
	res, apiErr := svc.RunDue(context.Background())
	require.Nil(t, apiErr)
	assert.Equal(t, 2, res.Started, "a board without its key is not started")
	assert.Equal(t, []string{site.ID, board.ID}, claimed)
	assert.Len(t, sources.Finished, 2)
}

func TestBoardConfigsReadTheAdminKeysPerKind(t *testing.T) {
	c := utils.AppConfig{JSearchAPIKey: "env", CareerjetAPIKey: "cj"}
	asked := []string{}
	cfgs := boardConfigs(c, func(kind string) string { asked = append(asked, kind); return "admin-" + kind })
	assert.Equal(t, "env", cfgs[feeds.JSearch].Key)
	require.NotNil(t, cfgs[feeds.JSearch].Token)
	assert.Equal(t, "admin-jsearch", cfgs[feeds.JSearch].Token())
	assert.Equal(t, "admin-careerjet", cfgs[feeds.Careerjet].Token())
	assert.Nil(t, cfgs[feeds.RemoteOK].Token, "free boards have no key")
	assert.Equal(t, []string{feeds.JSearch, feeds.Careerjet}, asked, "read on demand")

	assert.Nil(t, boardConfigs(c, nil)[feeds.JSearch].Token, "tracker off: env keys only")
}
