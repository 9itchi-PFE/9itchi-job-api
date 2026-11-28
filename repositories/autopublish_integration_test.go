//go:build integration

package repositories

import (
	"context"
	"sort"
	"testing"
	"time"

	"9itchi-job-api/models/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAutoPublishLock(t *testing.T) {
	store := newTestStore(t)
	repo := NewAutoPublishRepository(store)
	ctx := context.Background()

	unlock, ok, err := repo.TryLock(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	_, ok, err = NewAutoPublishRepository(store).TryLock(ctx)
	require.NoError(t, err)
	assert.False(t, ok, "another instance (another connection) cannot take it")
	unlock()
	unlock2, ok, err := repo.TryLock(ctx)
	require.NoError(t, err)
	assert.True(t, ok, "free again once given back")
	unlock2()
}

func TestAutoPublishQueries(t *testing.T) {
	store := newTestStore(t)
	repo, books, jobs := NewAutoPublishRepository(store), NewBookRepository(store), NewJobRepository(store)
	ctx := context.Background()
	today := time.Now().UTC().Truncate(24 * time.Hour)

	book := func(company, status string) string {
		b, err := books.Create(ctx, &db.Book{Company: company, Title: "PFE 2027", Year: 2027, PublishedOn: today, Status: status})
		require.NoError(t, err)
		return b.ID
	}
	draft, published, failed := book("Novapay", db.BookDraft), book("Shield", db.BookPublished), book("Gone", db.BookFailed)
	add := func(title, status, origin string, bookID *string) string {
		j := job(title, "Novapay", "", "internship", "Un sujet.", time.Now().UTC())
		j.ReviewStatus, j.Origin, j.BookID = status, origin, bookID
		_, _, err := jobs.Upsert(ctx, j)
		require.NoError(t, err)
		return anyID(t, store, title)
	}
	t1 := add("Topic 1", db.ReviewPending, db.OriginBook, &draft)
	add("Topic 2", db.ReviewPublished, db.OriginBook, &draft)
	p1 := add("Topic P", db.ReviewPending, db.OriginBook, &published)
	site := add("Offer site", db.ReviewPending, db.OriginSite, nil)
	board := add("Offer board", db.ReviewPending, db.OriginBoard, nil)
	add("Offer feed", db.ReviewPending, db.OriginFeed, nil)
	add("Offer online", db.ReviewPublished, db.OriginBoard, nil)
	closed := add("Offer closed", db.ReviewPending, db.OriginBoard, nil)
	_, err := store.Conn(ctx).Exec(ctx, `UPDATE jobs SET closes_on = $2 WHERE id = $1`, closed, today.AddDate(0, 0, -1))
	require.NoError(t, err)
	hidden := add("Topic H", db.ReviewHidden, db.OriginBook, &draft)
	_, err = store.Conn(ctx).Exec(ctx, `UPDATE jobs SET reviewed_by = $2 WHERE id = $1`, hidden, alice)
	require.NoError(t, err)
	otherBook := book("Other", db.BookDraft)
	otherHidden := add("Topic O", db.ReviewHidden, db.OriginBook, &otherBook)

	ids, err := repo.DraftBooks(ctx, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{draft, otherBook}, ids)
	ids, err = repo.PublishedWithPending(ctx, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{published}, ids)
	ids, err = repo.FailedBooks(ctx, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{failed}, ids)

	// Marked once its reading started: the book is « importing » by then.
	_, err = store.Conn(ctx).Exec(ctx, `UPDATE pfe_books SET status = 'importing' WHERE id = $1`, failed)
	require.NoError(t, err)
	ok, err := repo.MarkRetried(ctx, failed)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = repo.MarkRetried(ctx, failed)
	require.NoError(t, err)
	assert.False(t, ok, "once only")
	_, err = store.Conn(ctx).Exec(ctx, `UPDATE pfe_books SET status = 'failed' WHERE id = $1`, failed)
	require.NoError(t, err)
	ids, err = repo.FailedBooks(ctx, 10)
	require.NoError(t, err)
	assert.Empty(t, ids, "failed again after its automatic reading: not listed again")

	pending, err := repo.PendingTopics(ctx, draft, 10)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	assert.Equal(t, t1, pending[0].ID)
	assert.Nil(t, pending[0].ReviewNote)

	offers, err := repo.PendingOffers(ctx, 10, today)
	require.NoError(t, err)
	got := []string{}
	for _, o := range offers {
		got = append(got, o.ID)
	}
	want := []string{site, board}
	sort.Strings(got)
	sort.Strings(want)
	assert.Equal(t, want, got, "collected offers still open only: no book topic, no feed, nothing published, nothing closed")

	n, err := repo.CountPendingTopics(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, n)

	// Fill adds only what the topic lacks.
	start := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	require.NoError(t, repo.Fill(ctx, t1, db.JobFill{Location: "Sfax", StartsOn: &start, DurationMonths: ptrI(6), WorkMode: "hybrid",
		Skills: []string{"Go"}}))
	other := start.AddDate(0, 1, 0)
	require.NoError(t, repo.Fill(ctx, t1, db.JobFill{Location: "Tunis", StartsOn: &other, DurationMonths: ptrI(4), WorkMode: "remote",
		Skills: []string{"Java"}}))
	require.NoError(t, repo.Fill(ctx, t1, db.JobFill{}))
	j, err := jobs.GetByID(ctx, t1)
	require.NoError(t, err)
	assert.Equal(t, "Sfax", j.Location)
	assert.Equal(t, "2027-02-01", j.StartsOn.Format("2006-01-02"))
	assert.Equal(t, 6, *j.DurationMonths)
	assert.Equal(t, "hybrid", *j.WorkMode)
	assert.Equal(t, []string{"Go"}, j.Skills)

	// The note is kept while pending and cleared by publishing, by an automatic Publish as by SetReview.
	require.NoError(t, repo.SetNote(ctx, t1, "description trop courte"))
	require.NoError(t, repo.SetNote(ctx, site, "entreprise manquante"))
	j, err = jobs.GetByID(ctx, t1)
	require.NoError(t, err)
	require.NotNil(t, j.ReviewNote)
	assert.Equal(t, "description trop courte", *j.ReviewNote)
	topics, err := books.Topics(ctx, draft, 10)
	require.NoError(t, err)
	noted := 0
	for _, tp := range topics {
		if tp.ReviewNote != nil {
			noted++
		}
	}
	assert.Equal(t, 1, noted, "the admin's topic list shows the note")
	rows, _, err := jobs.Search(ctx, db.JobFilter{Review: db.ReviewPending, Origin: db.OriginSite, Limit: 10})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "entreprise manquante", *rows[0].ReviewNote, "the review queue shows the note")

	// An automatic publishing skips the topics an admin hid (or published) meanwhile.
	n, err = repo.PublishBook(ctx, otherBook, []string{otherHidden}, today)
	require.NoError(t, err)
	assert.Zero(t, n)
	b, err := books.GetByID(ctx, otherBook)
	require.NoError(t, err)
	assert.Equal(t, db.BookDraft, b.Status, "no topic published: the book stays draft")

	n, err = repo.PublishBook(ctx, draft, []string{t1, hidden, anyID(t, store, "Topic 2")}, today)
	require.NoError(t, err)
	assert.Equal(t, 1, n, "only the pending topic")
	var status string
	var by *string
	require.NoError(t, store.Conn(ctx).QueryRow(ctx, `SELECT review_status, reviewed_by::text FROM jobs WHERE id = $1`, hidden).Scan(&status, &by))
	assert.Equal(t, db.ReviewHidden, status)
	require.NotNil(t, by)
	assert.Equal(t, alice, *by, "the admin's review is kept")
	var note *string
	var reviewer *string
	require.NoError(t, store.Conn(ctx).QueryRow(ctx, `SELECT review_note, reviewed_by::text FROM jobs WHERE id = $1`, t1).Scan(&note, &reviewer))
	assert.Nil(t, note)
	assert.Nil(t, reviewer, "published by no admin")
	b, err = books.GetByID(ctx, draft)
	require.NoError(t, err)
	assert.Equal(t, db.BookPublished, b.Status)

	ok, err = repo.PublishPending(ctx, p1)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = repo.PublishPending(ctx, p1)
	require.NoError(t, err)
	assert.False(t, ok, "already published")
	ok, err = repo.PublishPending(ctx, hidden)
	require.NoError(t, err)
	assert.False(t, ok, "hidden by an admin: left hidden")

	ok, err = jobs.SetReview(ctx, site, db.ReviewPublished, "")
	require.NoError(t, err)
	require.True(t, ok)
	j, err = jobs.GetByID(ctx, site)
	require.NoError(t, err)
	assert.Nil(t, j.ReviewNote)

	require.NoError(t, repo.SetNote(ctx, site, "x"))
	j, err = jobs.GetByID(ctx, site)
	require.NoError(t, err)
	assert.Nil(t, j.ReviewNote, "a published offer gets no note")

	require.NoError(t, repo.SetNote(ctx, board, "x"))
	ok, err = jobs.SetReview(ctx, board, db.ReviewHidden, alice)
	require.NoError(t, err)
	require.True(t, ok)
	j, err = jobs.GetByID(ctx, board)
	require.NoError(t, err)
	assert.NotNil(t, j.ReviewNote, "hiding keeps the note")
	assert.NotEmpty(t, p1)
}

func ptrI(n int) *int { return &n }
