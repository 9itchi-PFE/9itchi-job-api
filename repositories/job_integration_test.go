//go:build integration

package repositories

import (
	"context"
	"strings"
	"testing"
	"time"

	"9itchi-job-api/models/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// job is a published offer (what students see); tests about the review queue set ReviewStatus themselves.
func job(title, company, location, contract, desc string, posted time.Time) *db.Job {
	return &db.Job{ReviewStatus: db.ReviewPublished,
		Title: title, Company: company, Location: location, ContractType: contract,
		SourceURL: "https://x.io/" + title, Source: "test", Description: desc, PostedAt: posted,
		Hash: strings.ToLower(title + "|" + company + "|" + location),
	}
}

func TestUpsertDedup(t *testing.T) {
	repo := NewJobRepository(newTestStore(t))
	ctx := context.Background()
	t0 := time.Now().Add(-48 * time.Hour).UTC()

	ins, upd, err := repo.Upsert(ctx, job("Go Dev", "Acme", "Paris", "full_time", "old", t0))
	require.NoError(t, err)
	assert.True(t, ins)
	assert.False(t, upd)

	// older duplicate: untouched
	ins, upd, err = repo.Upsert(ctx, job("Go Dev", "Acme", "Paris", "full_time", "older", t0.Add(-time.Hour)))
	require.NoError(t, err)
	assert.False(t, ins)
	assert.False(t, upd)

	// newer duplicate: refreshed
	ins, upd, err = repo.Upsert(ctx, job("Go Dev", "Acme", "Paris", "full_time", "new", t0.Add(time.Hour)))
	require.NoError(t, err)
	assert.False(t, ins)
	assert.True(t, upd)

	rows, total, err := repo.Search(ctx, db.JobFilter{Limit: 10})
	require.NoError(t, err)
	require.Equal(t, 1, total)
	assert.Equal(t, "new", rows[0].Snippet)
	assert.WithinDuration(t, t0.Add(time.Hour), rows[0].PostedAt, time.Second)
}

func TestContractTypeCheck(t *testing.T) {
	repo := NewJobRepository(newTestStore(t))
	_, _, err := repo.Upsert(context.Background(), job("T", "C", "L", "bogus", "", time.Now()))
	assert.Error(t, err)
}

func TestSearchFiltersAndSnippet(t *testing.T) {
	repo := NewJobRepository(newTestStore(t))
	ctx := context.Background()
	now := time.Now().UTC()
	long := strings.Repeat("x", 1000)
	for _, j := range []*db.Job{
		job("Backend Go", "Acme", "Paris, France", "full_time", long, now),
		job("Stage Data", "Beta", "Lyon", "internship", "python pandas", now.Add(-72*time.Hour)),
		job("Ops", "Gamma", "100%_Remote", "contract", "kubernetes", now.Add(-24*time.Hour)),
	} {
		_, _, err := repo.Upsert(ctx, j)
		require.NoError(t, err)
	}

	rows, total, err := repo.Search(ctx, db.JobFilter{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 3, total)
	assert.Equal(t, "Backend Go", rows[0].Title)
	assert.Len(t, rows[0].Snippet, 300)

	rows, _, err = repo.Search(ctx, db.JobFilter{Location: "paris", Limit: 10})
	require.NoError(t, err)
	require.Len(t, rows, 1)

	// The team's search: part of a title or company, case and accents aside.
	rows, _, err = repo.Search(ctx, db.JobFilter{Contains: "STAGE DÀ", Limit: 10})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "Stage Data", rows[0].Title)
	rows, _, err = repo.Search(ctx, db.JobFilter{Contains: "gam", Limit: 10})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "Ops", rows[0].Title)

	// wildcard chars are literal
	rows, _, err = repo.Search(ctx, db.JobFilter{Location: "%", Limit: 10})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "Ops", rows[0].Title)

	rows, _, err = repo.Search(ctx, db.JobFilter{ContractType: "internship", Limit: 10})
	require.NoError(t, err)
	require.Len(t, rows, 1)

	after := now.Add(-36 * time.Hour)
	_, total, err = repo.Search(ctx, db.JobFilter{PostedAfter: &after, Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 2, total)

	rows, total, err = repo.Search(ctx, db.JobFilter{Limit: 1, Offset: 1})
	require.NoError(t, err)
	assert.Equal(t, 3, total)
	require.Len(t, rows, 1)
	assert.Equal(t, "Ops", rows[0].Title)
}

func TestSearchFTSRanking(t *testing.T) {
	repo := NewJobRepository(newTestStore(t))
	ctx := context.Background()
	now := time.Now().UTC()
	// newest has the term only in the description; oldest has it in the title.
	for _, j := range []*db.Job{
		job("Developer", "Acme", "Paris", "other", "we use golang daily", now),
		job("Golang Engineer", "Beta", "Paris", "other", "backend", now.Add(-48*time.Hour)),
		job("Cook", "Gamma", "Paris", "other", "kitchen", now.Add(-24*time.Hour)),
	} {
		_, _, err := repo.Upsert(ctx, j)
		require.NoError(t, err)
	}

	rows, total, err := repo.Search(ctx, db.JobFilter{Query: "golang", Order: db.OrderRelevance, Limit: 10})
	require.NoError(t, err)
	require.Equal(t, 2, total)
	assert.Equal(t, "Golang Engineer", rows[0].Title)

	rows, _, err = repo.Search(ctx, db.JobFilter{Query: "golang", Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, "Developer", rows[0].Title)

	// websearch syntax: exclusion
	rows, _, err = repo.Search(ctx, db.JobFilter{Query: "golang -backend", Limit: 10})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "Developer", rows[0].Title)

	// company is searchable
	rows, _, err = repo.Search(ctx, db.JobFilter{Query: "gamma", Limit: 10})
	require.NoError(t, err)
	require.Len(t, rows, 1)
}

func TestGetByIDAndDelete(t *testing.T) {
	repo := NewJobRepository(newTestStore(t))
	ctx := context.Background()
	now := time.Now().UTC()
	_, _, err := repo.Upsert(ctx, job("Old", "A", "L", "other", strings.Repeat("d", 500), now.AddDate(0, 0, -90)))
	require.NoError(t, err)
	_, _, err = repo.Upsert(ctx, job("Fresh", "A", "L", "other", "d", now))
	require.NoError(t, err)

	rows, _, err := repo.Search(ctx, db.JobFilter{Limit: 10})
	require.NoError(t, err)
	require.Len(t, rows, 2)
	j, err := repo.GetByID(ctx, rows[0].ID)
	require.NoError(t, err)
	assert.Equal(t, "Fresh", j.Title)

	_, err = repo.GetByID(ctx, "123e4567-e89b-12d3-a456-426614174000")
	assert.ErrorIs(t, err, ErrNotFound)

	n, err := repo.DeleteOlderThan(ctx, now.AddDate(0, 0, -60))
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	_, total, err := repo.Search(ctx, db.JobFilter{Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
}

func TestPFEFieldsRoundTripAndFilters(t *testing.T) {
	store := newTestStore(t)
	repo := NewJobRepository(store)
	ctx := context.Background()
	now := time.Now().UTC()
	book, err := NewBookRepository(store).Create(ctx, &db.Book{Company: "Novapay", Title: "PFE 2027", Year: 2027, PublishedOn: now})
	require.NoError(t, err)
	day := func(d int) *time.Time { t := now.AddDate(0, 0, d).Truncate(24 * time.Hour); return &t }
	str := func(s string) *string { return &s }
	num := func(n int) *int { return &n }

	paid := job("Paid hybrid", "Novapay", "Sfax", "internship", "", now)
	paid.StipendTND, paid.DurationMonths, paid.WorkMode = num(800), num(6), str("hybrid")
	paid.StartsOn, paid.ClosesOn = day(60), day(3)
	paid.Skills, paid.PairOK = []string{"C++", "Linux"}, true
	paid.BookID, paid.ApplyEmail = &book.ID, str("rh@novapay.example")

	unpaid := job("Unpaid on site", "Beta", "Tunis", "internship", "", now.Add(-time.Hour))
	unpaid.StipendTND, unpaid.WorkMode = num(0), str("on_site")

	closed := job("Closed remote", "Gamma", "Sousse", "internship", "", now.Add(-2*time.Hour))
	closed.WorkMode, closed.ClosesOn = str("remote"), day(-1)

	for _, j := range []*db.Job{paid, unpaid, closed} {
		_, _, err := repo.Upsert(ctx, j)
		require.NoError(t, err)
	}

	rows, total, err := repo.Search(ctx, db.JobFilter{Limit: 10})
	require.NoError(t, err)
	require.Equal(t, 3, total)
	got := rows[0]
	assert.Equal(t, "Paid hybrid", got.Title)
	assert.Equal(t, 800, *got.StipendTND)
	assert.Equal(t, 6, *got.DurationMonths)
	assert.Equal(t, "hybrid", *got.WorkMode)
	assert.Equal(t, []string{"C++", "Linux"}, got.Skills)
	assert.True(t, got.PairOK)
	assert.True(t, got.EasyApply)
	assert.False(t, rows[1].EasyApply)
	assert.Equal(t, []string{}, rows[1].Skills)

	full, err := repo.GetByID(ctx, got.ID)
	require.NoError(t, err)
	assert.Equal(t, "rh@novapay.example", *full.ApplyEmail)
	assert.Equal(t, day(60).Format("2006-01-02"), full.StartsOn.Format("2006-01-02"))

	count := func(f db.JobFilter) int {
		f.Limit = 10
		_, n, err := repo.Search(ctx, f)
		require.NoError(t, err)
		return n
	}
	today := now.Truncate(24 * time.Hour)
	assert.Equal(t, 1, count(db.JobFilter{Paid: true}))
	assert.Equal(t, 2, count(db.JobFilter{Flexible: true}))
	assert.Equal(t, 1, count(db.JobFilter{EasyApply: true}))
	assert.Equal(t, 1, count(db.JobFilter{PairOK: true}))
	assert.Equal(t, 2, count(db.JobFilter{OpenOn: &today}), "the closed offer is hidden")
	assert.Equal(t, 1, count(db.JobFilter{Flexible: true, OpenOn: &today}))

	bad := job("Bad mode", "C", "L", "internship", "", now)
	bad.WorkMode = str("sometimes")
	_, _, err = repo.Upsert(ctx, bad)
	assert.Error(t, err, "work_mode CHECK")
}

// The « Pour toi » filter: skills match whatever the case, and an offer with no location passes a place choice.
func TestPreferenceSkillsAndPlaces(t *testing.T) {
	repo := NewJobRepository(newTestStore(t))
	ctx := context.Background()
	now := time.Now().UTC()

	sfax := job("Sfax Python", "A", "SFAX", "internship", "", now)
	sfax.Skills = []string{"Python"}
	tunis := job("Tunis Java", "B", "Tunis", "internship", "", now)
	tunis.Skills = []string{"Java"}
	nowhere := job("No location", "C", "", "internship", "", now)
	nowhere.Skills = []string{"React"}
	for _, j := range []*db.Job{sfax, tunis, nowhere} {
		_, _, err := repo.Upsert(ctx, j)
		require.NoError(t, err)
	}
	count := func(f db.JobFilter) int {
		f.Limit = 10
		_, n, err := repo.Search(ctx, f)
		require.NoError(t, err)
		return n
	}
	assert.Equal(t, 2, count(db.JobFilter{Skills: []string{"python", "JAVA"}}))
	assert.Equal(t, 2, count(db.JobFilter{Places: []string{"Sfax"}}), "Sfax and the offer with no location")
	assert.Equal(t, 1, count(db.JobFilter{Places: []string{"Sfax"}, Skills: []string{"python"}}))
}

func TestPublicIndex(t *testing.T) {
	store := newTestStore(t)
	repo := NewJobRepository(store)
	ctx := context.Background()
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	past, future := today.AddDate(0, 0, -1), today.AddDate(0, 0, 10)

	open := job("Ouvert", "Acme", "Sfax", "internship", "d", now)
	open.ClosesOn = &future
	noDate := job("Sans date", "Acme", "Sfax", "internship", "d", now)
	closed := job("Ferme", "Acme", "Sfax", "internship", "d", now)
	closed.ClosesOn = &past
	pending := job("En attente", "Acme", "Sfax", "internship", "d", now)
	pending.ReviewStatus = db.ReviewPending
	for _, j := range []*db.Job{open, noDate, closed, pending} {
		_, _, err := repo.Upsert(ctx, j)
		require.NoError(t, err)
	}

	got, err := repo.PublicIndex(ctx, today, 10)
	require.NoError(t, err)
	ids := map[string]bool{}
	for _, e := range got {
		ids[e.ID] = true
		assert.False(t, e.UpdatedAt.IsZero())
	}
	var openID, noDateID string
	require.NoError(t, store.Conn(ctx).QueryRow(ctx, `SELECT id::text FROM jobs WHERE title = 'Ouvert'`).Scan(&openID))
	require.NoError(t, store.Conn(ctx).QueryRow(ctx, `SELECT id::text FROM jobs WHERE title = 'Sans date'`).Scan(&noDateID))
	assert.Equal(t, map[string]bool{openID: true, noDateID: true}, ids, "published and still open only")

	got, err = repo.PublicIndex(ctx, today, 1)
	require.NoError(t, err)
	assert.Len(t, got, 1)
}

func TestPublicOffers(t *testing.T) {
	store := newTestStore(t)
	repo := NewJobRepository(store)
	ctx := context.Background()
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	past := today.AddDate(0, 0, -1)

	older := job("Ancien", "Acme", "Sfax", "internship", "d", now.Add(-48*time.Hour))
	newer := job("Récent", "Acme", "Tunis", "internship", "une longue description", now)
	email := "rh@acme.example"
	newer.ApplyEmail = &email
	closed := job("Fermé", "Acme", "Sfax", "internship", "d", now)
	closed.ClosesOn = &past
	pending := job("En attente", "Acme", "Sfax", "internship", "d", now)
	pending.ReviewStatus = db.ReviewPending
	for _, j := range []*db.Job{older, newer, closed, pending} {
		_, _, err := repo.Upsert(ctx, j)
		require.NoError(t, err)
	}

	got, err := repo.PublicOffers(ctx, today, 10)
	require.NoError(t, err)
	require.Len(t, got, 2, "published and still open only")
	assert.Equal(t, "Récent", got[0].Title, "newest first")
	assert.Equal(t, "Ancien", got[1].Title)
	assert.True(t, got[0].EasyApply)
	assert.Equal(t, "une longue description", got[0].Snippet)
	assert.False(t, got[0].Saved)

	got, err = repo.PublicOffers(ctx, today, 1)
	require.NoError(t, err)
	assert.Len(t, got, 1)
}

func TestMatchScore(t *testing.T) {
	store := newTestStore(t)
	jobs, prefs := NewJobRepository(store), NewPreferencesRepository(store)
	ctx := context.Background()
	now := time.Now().UTC()
	add := func(title, desc string, skills []string) {
		j := job(title, "Acme", "Tunis", "internship", desc, now)
		j.Skills = skills
		_, _, err := jobs.Upsert(ctx, j)
		require.NoError(t, err)
	}
	add("half", "", []string{"Go", "React"})
	add("full", "", []string{"go"})
	add("text", "Stage backend en Go avec Docker et Postgres", nil)
	add("none", "Comptabilite", nil)

	scores := func(f db.JobFilter) map[string]*int {
		f.Limit = 10
		rows, _, err := jobs.Search(ctx, f)
		require.NoError(t, err)
		out := map[string]*int{}
		for _, r := range rows {
			out[r.Title] = r.MatchScore
		}
		return out
	}
	for _, s := range scores(db.JobFilter{}) {
		assert.Nil(t, s, "no skills: no score")
	}
	got := scores(db.JobFilter{MatchSkills: []string{"go"}})
	assert.Equal(t, 33, *got["half"], "share of the offer's skills covered, out of at least 3")
	assert.Equal(t, 33, *got["full"], "one skill named and on the CV is no 100 %")
	assert.Equal(t, 20, *got["text"], "an offer without skills: the student's skills its text names, out of 5")
	assert.Equal(t, 0, *got["none"])

	// The skills of the student's preferences count too.
	user := "11111111-2222-4333-8444-555555555555"
	_, err := prefs.Save(ctx, &db.Preferences{UserID: user, Skills: []string{"React", "Docker"}, Topics: []string{}, Places: []string{},
		WorkModes: []string{}, Durations: []int16{}})
	require.NoError(t, err)
	got = scores(db.JobFilter{UserID: user, MatchSkills: []string{"go"}})
	assert.Equal(t, 67, *got["half"])
	assert.Equal(t, 40, *got["text"], "go and docker, out of 5")
	rows, _, err := jobs.Search(ctx, db.JobFilter{UserID: user, Order: db.OrderMatch, Limit: 10})
	require.NoError(t, err)
	require.Len(t, rows, 4)
	assert.ElementsMatch(t, []string{"half", "text"}, []string{rows[0].Title, rows[1].Title}, "sort=match uses the preferences' skills alone")
	assert.Equal(t, 20, *rows[1].MatchScore, "docker, out of 5")
	assert.Equal(t, 0, *rows[3].MatchScore)
}
