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

const (
	alice = "11111111-1111-4111-8111-111111111111"
	bob   = "22222222-2222-4222-8222-222222222222"
)

func TestBooksAndTopics(t *testing.T) {
	store := newTestStore(t)
	books, jobs := NewBookRepository(store), NewJobRepository(store)
	ctx := context.Background()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	url, pages, sector := "https://cdn.example/novapay.pdf", 24, "Paiement"

	b, err := books.Create(ctx, &db.Book{Company: "Novapay Systems", Sector: &sector, Title: "Sujets PFE 2027", Year: 2027,
		PublishedOn: today.AddDate(0, 0, -5), PdfURL: &url, Pages: &pages})
	require.NoError(t, err)
	older, err := books.Create(ctx, &db.Book{Company: "Shield Gate", Title: "PFE 2027", Year: 2027, PublishedOn: today.AddDate(0, 0, -30)})
	require.NoError(t, err)

	_, err = books.Create(ctx, &db.Book{Company: "X", Title: "T", Year: 2027, PublishedOn: today, PdfURL: ptrS("http://insecure.example/a.pdf")})
	assert.Error(t, err, "the PDF is served over https only")

	got, err := books.GetByID(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, 24, *got.Pages)
	_, err = books.GetByID(ctx, "00000000-0000-4000-8000-000000000000")
	assert.ErrorIs(t, err, ErrNotFound)

	topic := func(ref string, page int, topic string, closes *time.Time) {
		j := job("Topic "+ref, "Novapay Systems", "Sfax", "internship", "", time.Now().UTC())
		j.BookID, j.Ref, j.PdfPage, j.Topic, j.ClosesOn = &b.ID, &ref, &page, &topic, closes
		_, _, err := jobs.Upsert(ctx, j)
		require.NoError(t, err)
	}
	past := today.AddDate(0, 0, -1)
	topic("NP-05", 11, "web", nil)
	topic("NP-01", 5, "embedded", nil)
	topic("NP-08", 17, "data", &past)

	missing := "00000000-0000-4000-8000-000000000000"
	orphan := job("Orphan", "Co", "Tunis", "internship", "", time.Now().UTC())
	orphan.BookID = &missing
	_, _, err = jobs.Upsert(ctx, orphan)
	assert.Error(t, err, "book_id must point to a book")

	list, total, err := books.List(ctx, today, 10, 0)
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	require.Len(t, list, 2)
	assert.Equal(t, b.ID, list[0].ID, "newest first")
	assert.Equal(t, 2, list[0].OpenJobs, "the closed topic is not counted")
	assert.Equal(t, 0, list[1].OpenJobs)

	rows, n, err := jobs.Search(ctx, db.JobFilter{BookID: b.ID, Order: db.OrderBook, Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 3, n)
	assert.Equal(t, []string{"NP-01", "NP-05", "NP-08"}, []string{*rows[0].Ref, *rows[1].Ref, *rows[2].Ref}, "in PDF page order")
	assert.Equal(t, "embedded", *rows[0].Topic)

	counts, err := jobs.CountByBook(ctx, db.JobFilter{OpenOn: &today, Topics: []string{"web"}})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{b.ID: 1}, counts)

	exist, err := books.Existing(ctx, []string{b.ID, older.ID, missing})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{b.ID: true, older.ID: true}, exist)
	exist, err = books.Existing(ctx, nil)
	require.NoError(t, err)
	assert.Empty(t, exist)
}

func TestSavedJobs(t *testing.T) {
	store := newTestStore(t)
	jobs := NewJobRepository(store)
	ctx := context.Background()
	for _, title := range []string{"A", "B"} {
		_, _, err := jobs.Upsert(ctx, job(title, "Co", "Tunis", "internship", "", time.Now().UTC()))
		require.NoError(t, err)
	}
	all, _, err := jobs.Search(ctx, db.JobFilter{Limit: 10})
	require.NoError(t, err)
	a := all[0].ID

	found, err := jobs.Save(ctx, alice, a)
	require.NoError(t, err)
	assert.True(t, found)
	found, err = jobs.Save(ctx, alice, a)
	require.NoError(t, err)
	assert.True(t, found, "saving twice is fine")
	found, err = jobs.Save(ctx, alice, "00000000-0000-4000-8000-000000000000")
	require.NoError(t, err)
	assert.False(t, found)

	rows, n, err := jobs.Search(ctx, db.JobFilter{UserID: alice, SavedOnly: true, Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.True(t, rows[0].Saved)

	rows, _, err = jobs.Search(ctx, db.JobFilter{UserID: bob, Limit: 10})
	require.NoError(t, err)
	for _, r := range rows {
		assert.False(t, r.Saved, "another student's saves are not shown")
	}
	_, n, err = jobs.Search(ctx, db.JobFilter{UserID: bob, SavedOnly: true})
	require.NoError(t, err)
	assert.Zero(t, n)

	saved, err := jobs.IsSaved(ctx, alice, a)
	require.NoError(t, err)
	assert.True(t, saved)
	require.NoError(t, jobs.Unsave(ctx, alice, a))
	require.NoError(t, jobs.Unsave(ctx, alice, a), "forgetting twice is fine")
	saved, err = jobs.IsSaved(ctx, alice, a)
	require.NoError(t, err)
	assert.False(t, saved)
}

func TestSearchOrders(t *testing.T) {
	store := newTestStore(t)
	jobs := NewJobRepository(store)
	ctx := context.Background()
	now := time.Now().UTC()
	add := func(title string, skills []string, closesIn int) {
		j := job(title, "Co", "Tunis", "internship", "", now)
		j.Skills = skills
		if closesIn > 0 {
			c := now.Truncate(24*time.Hour).AddDate(0, 0, closesIn)
			j.ClosesOn = &c
		}
		_, _, err := jobs.Upsert(ctx, j)
		require.NoError(t, err)
	}
	add("half", []string{"C++", "Go"}, 20)
	add("full", []string{"c++"}, 30)
	add("none", []string{"Java", "Spring", "SQL"}, 3)
	add("open", nil, 0)

	titles := func(f db.JobFilter) []string {
		f.Limit = 10
		rows, _, err := jobs.Search(ctx, f)
		require.NoError(t, err)
		out := []string{}
		for _, r := range rows {
			out = append(out, r.Title)
		}
		return out
	}
	assert.Equal(t, []string{"full", "half", "none", "open"}, titles(db.JobFilter{Order: db.OrderMatch, MatchSkills: []string{"c++"}}),
		"share of the offer's skills on the CV, case-insensitive, then closing soonest")
	assert.Equal(t, []string{"none", "half", "full", "open"}, titles(db.JobFilter{Order: db.OrderClosing}))
	assert.Equal(t, []string{"half", "none", "open"}, titles(db.JobFilter{Order: db.OrderMatch, MatchSkills: []string{"c++"}, ExcludeID: idOf(t, jobs, "full")}))

	_, n, err := jobs.Search(ctx, db.JobFilter{})
	require.NoError(t, err)
	assert.Equal(t, 4, n, "limit 0 counts only")

	assert.ElementsMatch(t, []string{"full", "half"}, titles(db.JobFilter{Query: "C++"}), "a query naming a skill finds the offers listing it")
}

func idOf(t *testing.T, jobs JobRepository, title string) string {
	rows, _, err := jobs.Search(context.Background(), db.JobFilter{Limit: 50})
	require.NoError(t, err)
	for _, r := range rows {
		if r.Title == title {
			return r.ID
		}
	}
	t.Fatalf("no job %q", title)
	return ""
}

func ptrS(s string) *string { return &s }
