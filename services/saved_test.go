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

const jobID = "123e4567-e89b-12d3-a456-426614174000"
const bookID = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"

var day = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

func empty(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) { return nil, 0, nil }

// withPrefs is a preferences repository of a student who wants hybrid or remote embedded work in Sfax.
func withPrefs() *mocks.PreferencesRepository {
	return &mocks.PreferencesRepository{GetFn: func(context.Context, string) (*db.Preferences, error) {
		return &db.Preferences{UserID: userID, Topics: []string{"embedded"}, Skills: []string{"C++"}, Places: []string{"Sfax"}, WorkModes: []string{"hybrid", "remote"}}, nil
	}}
}

func TestListJobsTabs(t *testing.T) {
	t.Run("for you applies the saved preferences, then the explicit filters", func(t *testing.T) {
		repo := &mocks.JobRepository{SearchFn: empty}
		svc := newSvc(repo)
		svc.prefs = withPrefs()
		_, apiErr := svc.ListJobs(context.Background(), userID, api.ListJobsQuery{Tab: "for_you", Q: "linux", PairOK: true})
		require.Nil(t, apiErr)
		f := repo.Filter
		assert.Equal(t, []string{"embedded"}, f.Topics)
		assert.Equal(t, []string{"C++"}, f.Skills)
		assert.Equal(t, []string{"Sfax"}, f.Places)
		assert.Equal(t, []string{"hybrid", "remote"}, f.WorkModes)
		assert.True(t, f.PairOK, "the explicit filter")
		assert.Equal(t, "linux", f.Query)
		assert.Equal(t, 20, f.Limit)
		assert.Equal(t, day, *f.OpenOn)
	})
	t.Run("for you without preferences is every open offer", func(t *testing.T) {
		repo := &mocks.JobRepository{SearchFn: empty}
		_, apiErr := newSvc(repo).ListJobs(context.Background(), userID, api.ListJobsQuery{Tab: "for_you"})
		require.Nil(t, apiErr)
		assert.Empty(t, repo.Filter.Topics)
		assert.False(t, repo.Filter.Paid)
	})
	t.Run("for you fails when preferences cannot be read", func(t *testing.T) {
		svc := newSvc(&mocks.JobRepository{SearchFn: empty})
		svc.prefs = &mocks.PreferencesRepository{GetFn: func(context.Context, string) (*db.Preferences, error) { return nil, errors.New("down") }}
		_, apiErr := svc.ListJobs(context.Background(), userID, api.ListJobsQuery{Tab: "for_you"})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
	})
	t.Run("saved keeps the user's saved offers", func(t *testing.T) {
		repo := &mocks.JobRepository{SearchFn: empty}
		_, apiErr := newSvc(repo).ListJobs(context.Background(), userID, api.ListJobsQuery{Tab: "saved"})
		require.Nil(t, apiErr)
		assert.True(t, repo.Filter.SavedOnly)
		assert.Equal(t, userID, repo.Filter.UserID)
	})
	t.Run("more filters, match order and book", func(t *testing.T) {
		repo := &mocks.JobRepository{SearchFn: empty}
		_, apiErr := newSvc(repo).ListJobs(context.Background(), userID, api.ListJobsQuery{
			Topic: "web", DurationMonths: 6, StartMonth: "2027-02", WorkMode: "remote", BookID: "AAAAAAAA-BBBB-4CCC-8DDD-EEEEEEEEEEEE",
			Skill: []string{" C++ ", "", "Linux"}, Sort: "match",
		})
		require.Nil(t, apiErr)
		f := repo.Filter
		assert.Equal(t, []string{"web"}, f.Topics)
		assert.Equal(t, 6, f.Duration)
		assert.Equal(t, time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), *f.StartMonth)
		assert.Equal(t, "remote", f.WorkMode)
		assert.Equal(t, bookID, f.BookID)
		assert.Equal(t, []string{"c++", "linux"}, f.MatchSkills)
		assert.Equal(t, db.OrderMatch, f.Order)
	})
	t.Run("bad user", func(t *testing.T) {
		_, apiErr := newSvc(&mocks.JobRepository{SearchFn: empty}).ListJobs(context.Background(), "u", api.ListJobsQuery{})
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	})
}

func TestCounts(t *testing.T) {
	repo := &mocks.JobRepository{SearchFn: func(_ context.Context, f db.JobFilter) ([]*db.JobSummary, int, error) {
		switch {
		case f.SavedOnly:
			return nil, 1, nil
		case f.PostedAfter != nil:
			return nil, 6, nil
		case len(f.WorkModes) > 0:
			return nil, 38, nil
		}
		return nil, 214, nil
	}}
	svc := newSvc(repo)
	svc.prefs = withPrefs()
	res, apiErr := svc.Counts(context.Background(), userID)
	require.Nil(t, apiErr)
	assert.Equal(t, api.JobCountsResponse{Open: 214, ForYou: 38, Saved: 1, NewToday: 6}, *res)
	for _, f := range repo.Filters {
		assert.Zero(t, f.Limit, "counts only")
		assert.Equal(t, day, *f.OpenOn)
	}
	// fixedNow is 12:00 UTC, 13:00 in Tunis: today started at 23:00 UTC the day before.
	assert.Equal(t, time.Date(2026, 5, 31, 23, 0, 0, 0, time.UTC), repo.Filters[3].PostedAfter.UTC())

	repo.SearchFn = func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) { return nil, 0, errors.New("down") }
	_, apiErr = svc.Counts(context.Background(), userID)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}

func TestSimilar(t *testing.T) {
	topic := "embedded"
	repo := &mocks.JobRepository{
		GetByIDFn: func(context.Context, string) (*db.Job, error) {
			return &db.Job{ID: jobID, Skills: []string{"C++", "Linux"}, Topic: &topic}, nil
		},
		SearchFn: func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) {
			return []*db.JobSummary{{ID: "2"}}, 1, nil
		},
	}
	res, apiErr := newSvc(repo).Similar(context.Background(), userID, jobID, 0)
	require.Nil(t, apiErr)
	require.Len(t, res.Items, 1)
	f := repo.Filter
	assert.Equal(t, jobID, f.ExcludeID)
	assert.Equal(t, 3, f.Limit)
	assert.Equal(t, []string{"embedded"}, f.Topics)
	assert.Equal(t, []string{"c++", "linux"}, f.MatchSkills)
	assert.Equal(t, db.OrderMatch, f.Order)
	assert.Equal(t, day, *f.OpenOn)

	repo.GetByIDFn = func(context.Context, string) (*db.Job, error) { return nil, repositories.ErrNotFound }
	_, apiErr = newSvc(repo).Similar(context.Background(), userID, jobID, 3)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusNotFound, apiErr.Code)

	_, apiErr = newSvc(repo).Similar(context.Background(), userID, "nope", 3)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
}

func TestSaveAndUnsave(t *testing.T) {
	var got []string
	repo := &mocks.JobRepository{
		SaveFn: func(_ context.Context, u, j string) (bool, error) {
			got = append(got, u, j)
			return j == jobID, nil
		},
		UnsaveFn: func(_ context.Context, u, j string) error { got = append(got, "un", j); return nil },
	}
	svc := newSvc(repo)
	require.Nil(t, svc.Save(context.Background(), userID, "123E4567-E89B-12D3-A456-426614174000"))
	assert.Equal(t, []string{userID, jobID}, got)

	apiErr := svc.Save(context.Background(), userID, "00000000-0000-4000-8000-000000000000")
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusNotFound, apiErr.Code)

	apiErr = svc.Save(context.Background(), userID, "x")
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)

	require.Nil(t, svc.Unsave(context.Background(), userID, jobID))
	assert.Equal(t, []string{"un", jobID}, got[len(got)-2:])

	repo.SaveFn = func(context.Context, string, string) (bool, error) { return false, errors.New("down") }
	repo.UnsaveFn = func(context.Context, string, string) error { return errors.New("down") }
	assert.Equal(t, http.StatusInternalServerError, svc.Save(context.Background(), userID, jobID).Code)
	assert.Equal(t, http.StatusInternalServerError, svc.Unsave(context.Background(), userID, jobID).Code)
	assert.Equal(t, http.StatusBadRequest, svc.Unsave(context.Background(), "u", jobID).Code)
}

func TestGetJobWithBookAndSaved(t *testing.T) {
	bid := bookID
	sector := "Paiement"
	repo := &mocks.JobRepository{
		GetByIDFn: func(context.Context, string) (*db.Job, error) { return &db.Job{ID: jobID, BookID: &bid}, nil },
		IsSavedFn: func(_ context.Context, u, j string) (bool, error) { return u == userID && j == jobID, nil },
		SearchFn:  func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) { return nil, 12, nil },
	}
	svc := newSvc(repo)
	svc.books = &mocks.BookRepository{GetByIDFn: func(context.Context, string) (*db.Book, error) {
		return &db.Book{ID: bookID, Company: "Novapay Systems", Sector: &sector, Title: "Sujets PFE 2027", Year: 2027}, nil
	}}
	res, apiErr := svc.GetJob(context.Background(), userID, jobID)
	require.Nil(t, apiErr)
	assert.True(t, res.Saved)
	require.NotNil(t, res.Book)
	assert.Equal(t, api.BookBrief{ID: bookID, Company: "Novapay Systems", Sector: &sector, Title: "Sujets PFE 2027", Year: 2027, OpenJobs: 12}, *res.Book)
	assert.Equal(t, bookID, repo.Filter.BookID)

	svc.books = &mocks.BookRepository{GetByIDFn: func(context.Context, string) (*db.Book, error) { return nil, repositories.ErrNotFound }}
	res, apiErr = svc.GetJob(context.Background(), userID, jobID)
	require.Nil(t, apiErr)
	assert.Nil(t, res.Book, "a deleted book is left out")

	svc.books = &mocks.BookRepository{GetByIDFn: func(context.Context, string) (*db.Book, error) { return nil, errors.New("down") }}
	_, apiErr = svc.GetJob(context.Background(), userID, jobID)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)

	repo.IsSavedFn = func(context.Context, string, string) (bool, error) { return false, errors.New("down") }
	_, apiErr = svc.GetJob(context.Background(), userID, jobID)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}
