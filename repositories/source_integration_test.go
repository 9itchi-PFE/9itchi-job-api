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

func TestSourcesAndRuns(t *testing.T) {
	store := newTestStore(t)
	sources, jobs := NewSourceRepository(store), NewJobRepository(store)
	ctx := context.Background()

	seeded, err := sources.List(ctx)
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(seeded), 8, "the first companies come with migration 0006")

	s, err := sources.Create(ctx, &db.Source{Company: "Acme", CareersURL: "https://acme.example/careers", Kind: "page", Places: []string{"Tunis"},
		EveryHours: 6, Enabled: true})
	require.NoError(t, err)
	assert.Equal(t, db.SourceIdle, s.State)
	_, err = sources.Create(ctx, &db.Source{Company: "Acme bis", CareersURL: "https://ACME.example/careers", Kind: "page", EveryHours: 6, Enabled: true})
	assert.ErrorIs(t, err, ErrConflict, "one source per careers page")
	_, err = sources.Create(ctx, &db.Source{Company: "Bad", CareersURL: "ftp://x", Kind: "page", EveryHours: 6})
	assert.Error(t, err)

	now := time.Now().UTC()
	due, err := sources.Due(ctx, now)
	require.NoError(t, err)
	ids := map[string]bool{}
	for _, d := range due {
		ids[d.ID] = true
	}
	assert.True(t, ids[s.ID], "never run: due")

	ok, err := sources.Claim(ctx, s.ID)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = sources.Claim(ctx, s.ID)
	require.NoError(t, err)
	assert.False(t, ok, "already running")

	require.NoError(t, sources.Finish(ctx, s.ID, db.RunResult{State: db.SourceOK, Found: 12, Inserted: 3}))
	got, err := sources.GetByID(ctx, s.ID)
	require.NoError(t, err)
	assert.Equal(t, db.SourceOK, got.State)
	assert.Equal(t, 3, got.LastNew)
	require.NotNil(t, got.LastRunAt)
	due, err = sources.Due(ctx, now)
	require.NoError(t, err)
	for _, d := range due {
		assert.NotEqual(t, s.ID, d.ID, "just ran: not due before 6 hours")
	}
	due, err = sources.Due(ctx, now.Add(7*time.Hour))
	require.NoError(t, err)
	found := false
	for _, d := range due {
		found = found || d.ID == s.ID
	}
	assert.True(t, found, "due again after its frequency")

	s.Company, s.Enabled = "Acme Tunisie", false
	up, err := sources.Update(ctx, s)
	require.NoError(t, err)
	assert.Equal(t, "Acme Tunisie", up.Company)
	assert.False(t, up.Enabled)

	// A collected offer waits for review and points to its source; students do not see it.
	j := job("Stage PFE Data", "Acme Tunisie", "Tunis", "internship", "", now)
	j.ReviewStatus, j.Origin, j.SourceID = db.ReviewPending, db.OriginSite, &s.ID
	ins, _, err := jobs.Upsert(ctx, j)
	require.NoError(t, err)
	assert.True(t, ins)
	_, n, err := jobs.Search(ctx, db.JobFilter{})
	require.NoError(t, err)
	assert.Zero(t, n, "pending offers are hidden from students")
	rows, n, err := jobs.Search(ctx, db.JobFilter{Review: db.ReviewPending, Limit: 5})
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Equal(t, db.OriginSite, rows[0].Origin)

	stored, err := jobs.GetByHash(ctx, j.Hash)
	require.NoError(t, err)
	known, err := jobs.KnownURLs(ctx, []string{j.SourceURL, "https://other.example"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{j.SourceURL: true}, known)
	names, err := jobs.KnownCompanies(ctx, []string{"acme tunisie", "nobody"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"acme tunisie": true}, names)

	ok, err = jobs.SetReview(ctx, stored.ID, db.ReviewPublished, "99999999-8888-4777-8666-555555555555")
	require.NoError(t, err)
	assert.True(t, ok)
	_, n, err = jobs.Search(ctx, db.JobFilter{})
	require.NoError(t, err)
	assert.Equal(t, 1, n, "published: students see it")
	again := job("Stage PFE Data", "Acme Tunisie", "Tunis", "internship", "", now.Add(time.Hour))
	again.ReviewStatus = db.ReviewPending
	_, updated, err := jobs.Upsert(ctx, again)
	require.NoError(t, err)
	assert.True(t, updated)
	reread, err := jobs.GetByID(ctx, stored.ID)
	require.NoError(t, err)
	assert.Equal(t, db.ReviewPublished, reread.ReviewStatus, "an update never resets the review")

	months := 6
	reread.Title, reread.DurationMonths, reread.Skills = "Stage PFE Data (BI)", &months, []string{"Power BI"}
	require.NoError(t, jobs.Edit(ctx, reread))
	edited, err := jobs.GetByID(ctx, stored.ID)
	require.NoError(t, err)
	assert.Equal(t, "Stage PFE Data (BI)", edited.Title)
	assert.Equal(t, 6, *edited.DurationMonths)

	require.NoError(t, sources.Record(ctx, db.Run{SourceID: &s.ID, Kind: "collect", Found: 12, Inserted: 1, Duplicates: 4}))
	require.NoError(t, sources.Record(ctx, db.Run{Kind: "cleanup", Removed: 2}))
	st, err := jobs.Stats(ctx, now.Add(-24*time.Hour), now.Truncate(24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, db.CollectStats{Online: 1, OnlineFromBook: 0, New24h: 1, Duplicates24h: 4, Expired: 2, Pending: 0}, *st)

	require.NoError(t, sources.Delete(ctx, s.ID))
	assert.ErrorIs(t, sources.Delete(ctx, s.ID), ErrNotFound)
	kept, err := jobs.GetByID(ctx, stored.ID)
	require.NoError(t, err)
	assert.Nil(t, kept.SourceID, "deleting a source keeps its offers")
}

func TestBoardSourcesDue(t *testing.T) {
	store := newTestStore(t)
	sources, jobs := NewSourceRepository(store), NewJobRepository(store)
	ctx := context.Background()

	all, err := sources.List(ctx)
	require.NoError(t, err)
	byKind := map[string]*db.Source{}
	for _, s := range all {
		byKind[s.Kind] = s
	}
	require.NotNil(t, byKind["remoteok"], "boards come with migration 0011")
	assert.False(t, byKind["tanitjobs"].Enabled)
	assert.False(t, byKind["theirstack"].Enabled)
	assert.True(t, byKind["adzuna"].Enabled)

	isDue := func(id string, now time.Time) bool {
		due, err := sources.Due(ctx, now)
		require.NoError(t, err)
		for _, d := range due {
			if d.ID == id {
				return true
			}
		}
		return false
	}
	now := time.Now().UTC()
	b := byKind["remoteok"]
	require.True(t, isDue(b.ID, now), "never run: due")

	// A failed run pauses the board; the cursor and the calls are kept.
	until := now.Add(2 * time.Hour)
	require.NoError(t, sources.Finish(ctx, b.ID, db.RunResult{State: db.SourceError, Error: "x", Cursor: 4, BlockedUntil: &until, FailCount: 1, Calls: 2}))
	got, err := sources.GetByID(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, 4, got.Cursor)
	assert.Equal(t, 1, got.FailCount)
	assert.Equal(t, 2, got.CallsUsed)
	require.NotNil(t, got.CallsMonth)
	assert.False(t, isDue(b.ID, now.Add(time.Hour+30*time.Minute)), "paused")
	got.EveryHours = 1
	_, err = sources.Update(ctx, got)
	require.NoError(t, err)
	assert.False(t, isDue(b.ID, now.Add(time.Hour+30*time.Minute)), "paused, even past its frequency")
	assert.True(t, isDue(b.ID, now.Add(3*time.Hour)), "due again after the pause")

	// The calls of the month add up until the cap; a new month starts over.
	require.NoError(t, sources.Finish(ctx, b.ID, db.RunResult{State: db.SourceOK, Cursor: 5, Calls: 3}))
	got, err = sources.GetByID(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, 5, got.CallsUsed)
	assert.Nil(t, got.BlockedUntil)
	assert.Zero(t, got.FailCount, "a successful run resets the breaker")
	got.MonthlyCap = 5
	_, err = sources.Update(ctx, got)
	require.NoError(t, err)
	later := now.Add(2 * time.Hour)
	if later.Month() == now.Month() {
		assert.False(t, isDue(b.ID, later), "cap reached this month")
	}
	assert.True(t, isDue(b.ID, now.AddDate(0, 1, 0)), "a new month starts over")

	// A board offer can be stored, and the review queue filters by source and origin.
	j := job("Stage PFE Go", "Acme", "Remote", "internship", "", now)
	j.ReviewStatus, j.Origin, j.SourceID = db.ReviewPending, db.OriginBoard, &b.ID
	_, _, err = jobs.Upsert(ctx, j)
	require.NoError(t, err)
	_, n, err := jobs.Search(ctx, db.JobFilter{Review: db.ReviewPending, SourceID: b.ID, Origin: db.OriginBoard})
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	_, n, err = jobs.Search(ctx, db.JobFilter{Review: db.ReviewPending, Origin: db.OriginSite})
	require.NoError(t, err)
	assert.Zero(t, n)
}
