package services

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"9itchi-job-api/core"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/repositories"
	"9itchi-job-api/services/mocks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const uid = "11111111-1111-4111-8111-111111111111"

func ptr[T any](v T) *T { return &v }

func newPrefs() (*preferencesService, *mocks.PreferencesRepository, *mocks.JobRepository) {
	repo := &mocks.PreferencesRepository{}
	jobs := &mocks.JobRepository{SearchFn: func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) { return nil, 43, nil }}
	return &preferencesService{repo: repo, jobs: jobs, now: func() time.Time { return fixedNow }}, repo, jobs
}

func TestGetPreferencesWhenNoneSaved(t *testing.T) {
	svc, repo, _ := newPrefs()
	repo.GetFn = func(context.Context, string) (*db.Preferences, error) { return nil, repositories.ErrNotFound }
	res, apiErr := svc.Get(context.Background(), uid)
	require.Nil(t, apiErr)
	assert.Equal(t, 6, res.Unanswered)
	assert.Equal(t, []string{}, res.Skills)
	assert.Nil(t, res.UpdatedAt)

	repo.GetFn = func(context.Context, string) (*db.Preferences, error) { return nil, errors.New("db down") }
	_, apiErr = svc.Get(context.Background(), uid)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
	_, apiErr = svc.Get(context.Background(), "nope")
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
}

func TestSavePreferencesCleansAndCounts(t *testing.T) {
	svc, repo, _ := newPrefs()
	res, apiErr := svc.Save(context.Background(), uid, api.Preferences{
		Topics: []string{"web", "embedded", "web"}, Skills: []string{" C++ ", "c++", "React", ""},
		Places: []string{"Sfax", "anywhere"}, WorkModes: []string{"remote", "hybrid", "remote"}, StartMonth: ptr("2027-02"), Durations: []int{6, 3, 6},
	})
	require.Nil(t, apiErr)
	assert.Equal(t, []string{"web", "embedded"}, repo.Saved.Topics)
	assert.Equal(t, []string{"C++", "React"}, repo.Saved.Skills)
	assert.Equal(t, []string{"anywhere"}, repo.Saved.Places, "anywhere replaces the cities")
	assert.Equal(t, []string{"hybrid", "remote"}, repo.Saved.WorkModes, "several modes, no duplicates")
	assert.Equal(t, []int16{3, 6}, repo.Saved.Durations, "several durations, no duplicates")
	assert.Equal(t, []int{3, 6}, res.Durations)
	assert.Equal(t, time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), *repo.Saved.StartMonth)
	assert.Equal(t, "2027-02", *res.StartMonth)
	assert.Equal(t, 0, res.Unanswered, "all six questions are known except none")

	_, apiErr = svc.Save(context.Background(), uid, api.Preferences{Topics: []string{"gardening"}})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)

	repo.SaveFn = func(context.Context, *db.Preferences) (*db.Preferences, error) { return nil, errors.New("db down") }
	_, apiErr = svc.Save(context.Background(), uid, api.Preferences{})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}

func TestPreviewBuildsTheFilter(t *testing.T) {
	svc, _, jobs := newPrefs()
	res, apiErr := svc.Preview(context.Background(), api.Preferences{
		Skills: []string{"C++"}, Places: []string{"Sfax", "remote"}, WorkModes: []string{"hybrid", "remote"}, StartMonth: ptr("2027-02"),
		Durations: []int{6, 4},
	})
	require.Nil(t, apiErr)
	assert.Equal(t, 43, res.Count)
	assert.Equal(t, 1, res.Unanswered, "topics")
	f := jobs.Filter
	assert.Equal(t, []string{"C++"}, f.Skills)
	assert.Equal(t, []string{"Sfax"}, f.Places)
	assert.True(t, f.AnyRemote)
	assert.Equal(t, []string{"hybrid", "remote"}, f.WorkModes)
	assert.Equal(t, []int{4, 6}, f.Durations)
	require.NotNil(t, f.OpenOn, "closed offers are left out")
	assert.Equal(t, time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), *f.StartMonth)

	_, _ = svc.Preview(context.Background(), api.Preferences{Places: []string{"anywhere", "Sfax"}})
	assert.Empty(t, jobs.Filter.Places)
	assert.False(t, jobs.Filter.AnyRemote)
	assert.Empty(t, jobs.Filter.WorkModes)
	assert.Empty(t, jobs.Filter.Durations)

	jobs.SearchFn = func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) {
		return nil, 0, errors.New("db down")
	}
	_, apiErr = svc.Preview(context.Background(), api.Preferences{})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}

type prefEvents struct {
	names    []string
	payloads []any
	err      error
}

func (p *prefEvents) Publish(_ context.Context, name string, payload any) error {
	p.names, p.payloads = append(p.names, name), append(p.payloads, payload)
	return p.err
}

// The first answers of a student are announced once; changing them later, an unknown past or a failed save are not.
func TestFirstPreferencesAreAnnounced(t *testing.T) {
	svc, repo, _ := newPrefs()
	events := &prefEvents{}
	svc.events = events
	in := api.Preferences{Topics: []string{"web"}}

	_, apiErr := svc.Save(context.Background(), uid, in)
	require.Nil(t, apiErr)
	require.Equal(t, []string{core.EventPreferencesFirstSaved}, events.names)
	assert.Equal(t, map[string]any{"user_id": uid}, events.payloads[0], "nothing but who")

	repo.GetFn = func(context.Context, string) (*db.Preferences, error) { return &db.Preferences{UserID: uid}, nil }
	_, apiErr = svc.Save(context.Background(), uid, in)
	require.Nil(t, apiErr)
	assert.Len(t, events.names, 1, "changing the answers is not a first")

	repo.GetFn = func(context.Context, string) (*db.Preferences, error) { return nil, errors.New("db down") }
	_, apiErr = svc.Save(context.Background(), uid, in)
	require.Nil(t, apiErr, "the save does not depend on the lookup")
	assert.Len(t, events.names, 1)

	repo.GetFn = nil
	repo.SaveFn = func(context.Context, *db.Preferences) (*db.Preferences, error) { return nil, errors.New("db down") }
	_, apiErr = svc.Save(context.Background(), uid, in)
	require.NotNil(t, apiErr)
	assert.Len(t, events.names, 1, "nothing saved, nothing announced")

	repo.SaveFn = nil
	events.err = assert.AnError
	_, apiErr = svc.Save(context.Background(), uid, in)
	require.Nil(t, apiErr, "a publish that fails does not fail the save")
}
