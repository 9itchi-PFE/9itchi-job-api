//go:build integration

package repositories

import (
	"context"
	"testing"
	"time"

	"9itchi-job-api/models/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClaimClosingOncePerSavedOffer(t *testing.T) {
	store := newTestStore(t)
	jobs, alerts := NewJobRepository(store), NewAlertRepository(store)
	ctx := context.Background()
	const u1, u2 = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	today := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	day := func(n int) *time.Time { d := today.AddDate(0, 0, n); return &d }

	add := func(title string, closes *time.Time, status string) string {
		j := job(title, "Acme", "Tunis", "internship", "", time.Now().UTC())
		j.ClosesOn, j.ReviewStatus = closes, status
		_, _, err := jobs.Upsert(ctx, j)
		require.NoError(t, err)
		got, err := jobs.GetByHash(ctx, j.Hash)
		require.NoError(t, err)
		return got.ID
	}
	soon := add("soon", day(2), db.ReviewPublished)
	todayJob := add("today", day(0), db.ReviewPublished)
	for _, id := range []string{soon, todayJob, add("later", day(10), db.ReviewPublished), add("past", day(-1), db.ReviewPublished),
		add("open-ended", nil, db.ReviewPublished), add("hidden", day(1), "hidden")} {
		ok, err := jobs.Save(ctx, u1, id)
		require.NoError(t, err)
		require.True(t, ok)
	}
	_, err := jobs.Save(ctx, u2, soon)
	require.NoError(t, err)

	got, err := alerts.ClaimClosing(ctx, today, today.AddDate(0, 0, 3), 2)
	require.NoError(t, err)
	require.Len(t, got, 2, "the limit holds")
	assert.Equal(t, todayJob, got[0].JobID, "closing soonest first")
	assert.Equal(t, "today", got[0].Title)
	assert.Equal(t, "Acme", got[0].Company)
	assert.Equal(t, today, got[0].ClosesOn.UTC())

	rest, err := alerts.ClaimClosing(ctx, today, today.AddDate(0, 0, 3), 10)
	require.NoError(t, err)
	require.Len(t, rest, 1, "what was claimed is not handed out again; later, past, open-ended and hidden offers never are")
	seen := map[string]bool{}
	for _, a := range append(got, rest...) {
		seen[a.UserID+"/"+a.JobID] = true
	}
	assert.Equal(t, map[string]bool{u1 + "/" + todayJob: true, u1 + "/" + soon: true, u2 + "/" + soon: true}, seen)

	again, err := alerts.ClaimClosing(ctx, today, today.AddDate(0, 0, 3), 10)
	require.NoError(t, err)
	assert.Empty(t, again)

	require.NoError(t, alerts.ReleaseClosing(ctx, u2, soon))
	again, err = alerts.ClaimClosing(ctx, today, today.AddDate(0, 0, 3), 10)
	require.NoError(t, err)
	require.Len(t, again, 1, "a released claim is tried again")
	assert.Equal(t, u2, again[0].UserID)
}

func TestClaimDigestsOnceADay(t *testing.T) {
	store := newTestStore(t)
	prefs, alerts := NewPreferencesRepository(store), NewAlertRepository(store)
	ctx := context.Background()
	const u1, u2 = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	start := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	for _, p := range []*db.Preferences{
		{UserID: u1, Topics: []string{"web"}, Skills: []string{"Go"}, Places: []string{"Sfax"}, WorkModes: []string{"remote"}, StartMonth: &start, Durations: []int16{6}},
		{UserID: u2, Topics: []string{}, Skills: []string{}, Places: []string{}, WorkModes: []string{}, Durations: []int16{}},
	} {
		_, err := prefs.Save(ctx, p)
		require.NoError(t, err)
	}
	cutoff := time.Now().Add(-20 * time.Hour)

	got, err := alerts.ClaimDigests(ctx, cutoff, 1)
	require.NoError(t, err)
	require.Len(t, got, 1, "the limit holds")
	rest, err := alerts.ClaimDigests(ctx, cutoff, 10)
	require.NoError(t, err)
	require.Len(t, rest, 1)
	byUser := map[string]db.DigestClaim{got[0].UserID: got[0], rest[0].UserID: rest[0]}
	require.Len(t, byUser, 2)
	c := byUser[u1]
	assert.Nil(t, c.Previous, "never told before")
	assert.Equal(t, []string{"Go"}, c.Skills)
	assert.Equal(t, []string{"remote"}, c.WorkModes)
	assert.Equal(t, []int16{6}, c.Durations)
	assert.Equal(t, start, c.StartMonth.UTC())
	assert.False(t, c.UpdatedAt.IsZero())

	again, err := alerts.ClaimDigests(ctx, cutoff, 10)
	require.NoError(t, err)
	assert.Empty(t, again, "told a moment ago")

	// A day later both are due again, and the claim says when they were last told.
	again, err = alerts.ClaimDigests(ctx, time.Now().Add(time.Hour), 10)
	require.NoError(t, err)
	require.Len(t, again, 2)
	require.NotNil(t, again[0].Previous)
	assert.WithinDuration(t, time.Now(), *again[0].Previous, time.Minute)

	// Released to "never told": due at once. Released to an old time: due, with that time as the previous one.
	require.NoError(t, alerts.ReleaseDigest(ctx, u1, nil))
	old := time.Now().Add(-48 * time.Hour).UTC().Truncate(time.Second)
	require.NoError(t, alerts.ReleaseDigest(ctx, u2, &old))
	again, err = alerts.ClaimDigests(ctx, cutoff, 10)
	require.NoError(t, err)
	require.Len(t, again, 2)
	assert.Equal(t, u1, again[0].UserID, "never told first")
	assert.Nil(t, again[0].Previous)
	assert.Equal(t, old, again[1].Previous.UTC())

	// Saving the answers again does not make a student due.
	_, err = prefs.Save(ctx, &db.Preferences{UserID: u1, Topics: []string{}, Skills: []string{}, Places: []string{}, WorkModes: []string{}, Durations: []int16{}})
	require.NoError(t, err)
	again, err = alerts.ClaimDigests(ctx, cutoff, 10)
	require.NoError(t, err)
	assert.Empty(t, again)
}

func TestSearchVisibleSince(t *testing.T) {
	store := newTestStore(t)
	repo := NewJobRepository(store)
	ctx := context.Background()
	for _, title := range []string{"old", "reviewed", "fresh"} {
		_, _, err := repo.Upsert(ctx, job(title, "Acme", "Tunis", "internship", "", time.Now().UTC()))
		require.NoError(t, err)
	}
	// "old" was added two days ago and needed no review; "reviewed" was added two days ago and published just now.
	_, err := store.Conn(ctx).Exec(ctx, `UPDATE jobs SET created_at = now() - interval '2 days' WHERE title IN ('old', 'reviewed')`)
	require.NoError(t, err)
	_, err = store.Conn(ctx).Exec(ctx, `UPDATE jobs SET reviewed_at = now() WHERE title = 'reviewed'`)
	require.NoError(t, err)

	since := time.Now().Add(-time.Hour)
	_, total, err := repo.Search(ctx, db.JobFilter{VisibleSince: &since})
	require.NoError(t, err)
	assert.Equal(t, 2, total, "what was added or published since then")
	_, total, err = repo.Search(ctx, db.JobFilter{})
	require.NoError(t, err)
	assert.Equal(t, 3, total)
}
