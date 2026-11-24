package services

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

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
	assert.Equal(t, 8, res.Unanswered)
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
		Places: []string{"Sfax", "anywhere"}, WorkMode: ptr("hybrid"), StartMonth: ptr("2027-02"), DurationMonths: ptr(6),
	})
	require.Nil(t, apiErr)
	assert.Equal(t, []string{"web", "embedded"}, repo.Saved.Topics)
	assert.Equal(t, []string{"C++", "React"}, repo.Saved.Skills)
	assert.Equal(t, []string{"anywhere"}, repo.Saved.Places, "anywhere replaces the cities")
	assert.Equal(t, time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), *repo.Saved.StartMonth)
	assert.Equal(t, "2027-02", *res.StartMonth)
	assert.Equal(t, 2, res.Unanswered, "paid and team are left")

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
		Skills: []string{"C++"}, Places: []string{"Sfax", "remote"}, WorkMode: ptr("hybrid"), StartMonth: ptr("2027-02"),
		DurationMonths: ptr(6), PaidOnly: ptr(true), Team: ptr("pair"),
	})
	require.Nil(t, apiErr)
	assert.Equal(t, 43, res.Count)
	assert.Equal(t, 1, res.Unanswered, "topics")
	f := jobs.Filter
	assert.Equal(t, []string{"C++"}, f.Skills)
	assert.Equal(t, []string{"Sfax"}, f.Places)
	assert.True(t, f.AnyRemote)
	assert.Equal(t, "hybrid", f.WorkMode)
	assert.Equal(t, 6, f.Duration)
	assert.True(t, f.Paid)
	assert.True(t, f.PairOK)
	require.NotNil(t, f.OpenOn, "closed offers are left out")
	assert.Equal(t, time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), *f.StartMonth)

	_, _ = svc.Preview(context.Background(), api.Preferences{Places: []string{"anywhere", "Sfax"}, PaidOnly: ptr(false), Team: ptr("both")})
	assert.Empty(t, jobs.Filter.Places)
	assert.False(t, jobs.Filter.AnyRemote)
	assert.False(t, jobs.Filter.Paid)
	assert.False(t, jobs.Filter.PairOK)

	jobs.SearchFn = func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) {
		return nil, 0, errors.New("db down")
	}
	_, apiErr = svc.Preview(context.Background(), api.Preferences{})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}
