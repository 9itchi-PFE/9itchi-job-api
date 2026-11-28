//go:build integration

package repositories

import (
	"context"
	"fmt"
	"testing"
	"time"

	"9itchi-job-api/models/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreferencesSaveAndGet(t *testing.T) {
	store := newTestStore(t)
	repo := NewPreferencesRepository(store)
	ctx := context.Background()
	const u = "11111111-1111-4111-8111-111111111111"
	_, err := repo.Get(ctx, u)
	assert.ErrorIs(t, err, ErrNotFound)

	start := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	p, err := repo.Save(ctx, &db.Preferences{UserID: u, Topics: []string{"web"}, Skills: []string{"C++"}, Places: []string{"Sfax"},
		WorkModes: []string{"hybrid", "remote"}, StartMonth: &start, Durations: []int16{3, 6}})
	require.NoError(t, err)
	assert.Equal(t, []string{"C++"}, p.Skills)
	assert.Equal(t, []string{"hybrid", "remote"}, p.WorkModes)
	assert.Equal(t, []int16{3, 6}, p.Durations)

	p, err = repo.Save(ctx, &db.Preferences{UserID: u, Topics: []string{}, Skills: []string{}, Places: []string{}, WorkModes: []string{}, Durations: []int16{}})
	require.NoError(t, err)
	assert.Empty(t, p.Skills, "a save replaces every answer")
	got, err := repo.Get(ctx, u)
	require.NoError(t, err)
	assert.Empty(t, got.WorkModes)

	bad := time.Date(2027, 2, 15, 0, 0, 0, 0, time.UTC)
	_, err = repo.Save(ctx, &db.Preferences{UserID: u, Topics: []string{}, Skills: []string{}, Places: []string{}, WorkModes: []string{}, Durations: []int16{}, StartMonth: &bad})
	assert.Error(t, err, "start_month is the first of a month")
	_, err = repo.Save(ctx, &db.Preferences{UserID: u, Topics: []string{}, Skills: []string{}, Places: []string{}, WorkModes: []string{"moon"}, Durations: []int16{}})
	assert.Error(t, err, "work modes are checked")
}

func TestSearchMatchFilters(t *testing.T) {
	store := newTestStore(t)
	repo := NewJobRepository(store)
	ctx := context.Background()
	now := time.Now().UTC()
	add := func(title, location, mode string, skills []string, months int, starts *time.Time) {
		j := job(title, "Co", location, "internship", "", now)
		if mode != "" {
			j.WorkMode = &mode
		}
		j.Skills = skills
		if months > 0 {
			j.DurationMonths = &months
		}
		j.StartsOn = starts
		_, _, err := repo.Upsert(ctx, j)
		require.NoError(t, err)
	}
	feb := time.Date(2027, 2, 10, 0, 0, 0, 0, time.UTC)
	mar := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	add("A", "Sfax, Tunisie", "hybrid", []string{"C++"}, 6, &feb)
	add("B", "Tunis", "remote", []string{"Java"}, 4, nil)
	add("C", "Sfax", "on_site", nil, 0, &mar)
	add("D", "Sousse", "", []string{"React"}, 6, nil)

	count := func(f db.JobFilter) int {
		f.Limit = 1
		_, total, err := repo.Search(ctx, f)
		require.NoError(t, err)
		return total
	}
	assert.Equal(t, 3, count(db.JobFilter{Skills: []string{"C++", "React"}}), "sharing a skill, or listing none")
	assert.Equal(t, 2, count(db.JobFilter{Places: []string{"sfax"}}))
	assert.Equal(t, 3, count(db.JobFilter{Places: []string{"Sfax"}, AnyRemote: true}))
	assert.Equal(t, 2, count(db.JobFilter{WorkMode: "hybrid"}), "hybrid, or not said")
	assert.Equal(t, 3, count(db.JobFilter{WorkModes: []string{"hybrid", "remote"}}), "hybrid or remote, or not said")
	assert.Equal(t, 3, count(db.JobFilter{Duration: 6}), "six months, or not said")
	assert.Equal(t, 4, count(db.JobFilter{Durations: []int{4, 6}}), "four or six months, or not said")
	start := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, 3, count(db.JobFilter{StartMonth: &start}), "starting in February, or not said")
	assert.Equal(t, 1, count(db.JobFilter{Places: []string{"%"}, AnyRemote: true}), "wildcards are escaped")
}

func TestPreferencesTopTerms(t *testing.T) {
	store := newTestStore(t)
	repo := NewPreferencesRepository(store)
	ctx := context.Background()
	for i, p := range []db.Preferences{
		{Topics: []string{"web"}, Skills: []string{"React", "Go"}},
		{Topics: []string{"web", "data"}, Skills: []string{"react "}},
		{Topics: []string{"data"}, Skills: []string{""}},
	} {
		p.UserID = fmt.Sprintf("11111111-1111-4111-8111-11111111111%d", i)
		p.Places, p.WorkModes, p.Durations = []string{}, []string{}, []int16{}
		_, err := repo.Save(ctx, &p)
		require.NoError(t, err)
	}
	terms, err := repo.TopTerms(ctx, 3)
	require.NoError(t, err)
	assert.Equal(t, []string{"data", "react", "web"}, terms, "most chosen first, lower-cased, blanks dropped")
}
