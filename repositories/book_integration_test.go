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
	n := 0
	add := func(title string, skills []string, closesIn int) {
		n++ // each offer is posted a minute after the one before
		contract := "internship"
		if title == "senior" {
			contract = "full_time"
		}
		j := job(title, "Co", "Tunis", contract, "", now.Add(time.Duration(n)*time.Minute))
		j.Skills = skills
		if closesIn > 0 {
			c := now.Truncate(24*time.Hour).AddDate(0, 0, closesIn)
			j.ClosesOn = &c
		}
		_, _, err := jobs.Upsert(ctx, j)
		require.NoError(t, err)
	}
	add("half", []string{"C++", "Go", "Docker", "Rust"}, 20)
	add("full", []string{"c++"}, 30)
	add("none", []string{"Java", "Spring", "SQL"}, 3)
	add("open", nil, 0)
	add("senior", []string{"c++"}, 0)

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
	assert.Equal(t, []string{"full", "half", "open", "none", "senior"}, titles(db.JobFilter{Order: db.OrderMatch, MatchSkills: []string{"c++"}}),
		"PFE offers first, then share of the offer's skills on the CV, case-insensitive, then newest")
	assert.Equal(t, []string{"none", "half", "full", "senior", "open"}, titles(db.JobFilter{Order: db.OrderClosing}))
	assert.Equal(t, []string{"half", "open", "none", "senior"}, titles(db.JobFilter{Order: db.OrderMatch, MatchSkills: []string{"c++"}, ExcludeID: idOf(t, jobs, "full")}))

	_, n, err := jobs.Search(ctx, db.JobFilter{})
	require.NoError(t, err)
	assert.Equal(t, 5, n, "limit 0 counts only")

	assert.ElementsMatch(t, []string{"full", "half", "senior"}, titles(db.JobFilter{Query: "C++"}), "a query naming a skill finds the offers listing it")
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

func TestImportedBook(t *testing.T) {
	store := newTestStore(t)
	books, jobs := NewBookRepository(store), NewJobRepository(store)
	ctx := context.Background()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	const admin = "00000000-0000-4000-8000-000000000001"
	pages := 3
	pdf := []byte("%PDF-1.4 the book")

	shown, err := books.Create(ctx, &db.Book{Company: "Shield Gate", Title: "PFE 2027", Year: 2027, PublishedOn: today})
	require.NoError(t, err)
	assert.Equal(t, db.BookPublished, shown.Status, "a book stored as before is shown")

	b, err := books.CreateImported(ctx, &db.Book{Company: "novapay", Title: "PFE book 2027", Year: 2027, PublishedOn: today, Pages: &pages,
		Status: db.BookImporting, ImportedBy: ptrS(admin)}, &db.BookFile{Filename: "novapay.pdf", Size: len(pdf), Data: pdf})
	require.NoError(t, err)
	assert.Equal(t, db.BookImporting, b.Status)
	assert.Equal(t, admin, *b.ImportedBy)

	// A book and its PDF are stored together or not at all.
	_, err = books.CreateImported(ctx, &db.Book{Company: "X", Title: "T", Year: 2027, PublishedOn: today, Status: db.BookImporting},
		&db.BookFile{Filename: "", Size: 1, Data: []byte("x")})
	require.Error(t, err)
	all, n, err := books.AdminList(ctx, "", "", 10, 0)
	require.NoError(t, err)
	require.Len(t, all, 2, "the book of the refused file is not kept")
	assert.Equal(t, 2, n)
	// A page of one status, and the count of every status.
	one, n, err := books.AdminList(ctx, db.BookImporting, "", 10, 0)
	require.NoError(t, err)
	require.Len(t, one, 1)
	assert.Equal(t, b.ID, one[0].ID)
	assert.Equal(t, 1, n)
	second, n, err := books.AdminList(ctx, "", "", 1, 1)
	require.NoError(t, err)
	require.Len(t, second, 1)
	assert.Equal(t, shown.ID, second[0].ID, "newest first: the second page holds the older book")
	assert.Equal(t, 2, n, "the total counts every page")
	// The team's search: company, title or file name, case and accents aside, « % » taken as itself.
	found, n, err := books.AdminList(ctx, "", "NOVAP", 10, 0)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, b.ID, found[0].ID)
	assert.Equal(t, 1, n)
	_, n, err = books.AdminList(ctx, "", "novapay.pdf", 10, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	_, n, err = books.AdminList(ctx, "", "%", 10, 0)
	require.NoError(t, err)
	assert.Equal(t, 0, n)
	counts, err := books.AdminCounts(ctx)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{db.BookPublished: 1, db.BookImporting: 1}, counts)

	// Students do not see it; the team does.
	list, total, err := books.List(ctx, today, 10, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	require.Len(t, list, 1)
	assert.Equal(t, shown.ID, list[0].ID)
	has, err := books.HasFile(ctx, b.ID)
	require.NoError(t, err)
	assert.True(t, has)
	has, err = books.HasFile(ctx, shown.ID)
	require.NoError(t, err)
	assert.False(t, has)
	f, err := books.GetFile(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, pdf, f.Data)
	_, err = books.GetFile(ctx, shown.ID)
	assert.ErrorIs(t, err, ErrNotFound)

	// The reading ends: details found, topics to check.
	require.NoError(t, books.SetMeta(ctx, b.ID, &db.Book{Company: "Novapay Systems", City: ptrS("Sfax"), Year: 2028}))
	six := 6
	topic := func(ref string, page int, skills []string, desc string) string {
		j := job("Sujet "+ref, "Novapay Systems", "Sfax", "internship", desc, time.Now().UTC())
		j.BookID, j.Ref, j.PdfPage, j.Skills, j.DurationMonths = &b.ID, &ref, &page, skills, &six
		j.ReviewStatus, j.Origin = db.ReviewPending, db.OriginBook
		_, _, err := jobs.Upsert(ctx, j)
		require.NoError(t, err)
		return anyID(t, store, "Sujet "+ref)
	}
	j2 := topic("NP-02", 3, nil, "court")
	j1 := topic("NP-01", 2, []string{"Kotlin"}, "Tu conçois un module de synchronisation.")
	var before time.Time
	require.NoError(t, store.Conn(ctx).QueryRow(ctx, `UPDATE pfe_books SET updated_at = now() - interval '1 hour' WHERE id = $1 RETURNING updated_at`, b.ID).Scan(&before))
	require.NoError(t, books.Touch(ctx, b.ID))
	var touched time.Time
	require.NoError(t, store.Conn(ctx).QueryRow(ctx, `SELECT updated_at FROM pfe_books WHERE id = $1`, b.ID).Scan(&touched))
	assert.True(t, touched.After(before.Add(50*time.Minute)), "a reading that starts moves the book's clock")

	require.NoError(t, books.Finish(ctx, b.ID, db.BookDraft, db.BookErrPartial))
	require.NoError(t, books.Finish(ctx, b.ID, db.BookFailed, db.BookErrAI), "only a book being read changes")
	require.NoError(t, books.Touch(ctx, b.ID), "touching a book already read changes nothing")

	got, err := books.AdminGet(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, db.BookDraft, got.Status)
	assert.Equal(t, db.BookErrPartial, got.ImportError)
	assert.Equal(t, "Novapay Systems", got.Company)
	assert.Equal(t, "PFE book 2027", got.Title, "an empty value keeps what is stored")
	assert.Equal(t, 2028, got.Year)
	assert.Equal(t, "novapay.pdf", *got.Filename)
	assert.Equal(t, len(pdf), *got.FileSize)
	assert.Equal(t, 2, got.Pending)
	_, err = books.AdminGet(ctx, "00000000-0000-4000-8000-000000000000")
	assert.ErrorIs(t, err, ErrNotFound)

	topics, err := books.Topics(ctx, b.ID, 10)
	require.NoError(t, err)
	require.Len(t, topics, 2)
	assert.Equal(t, j1, topics[0].ID, "in the order of the pages")
	assert.Equal(t, []string{"Kotlin"}, topics[0].Skills)
	assert.Equal(t, len([]rune("Tu conçois un module de synchronisation.")), topics[0].SubjectLen)
	assert.Equal(t, 6, *topics[0].DurationMonths)

	// « Informations communes » reach the topics not published yet.
	start := today.AddDate(0, 2, 0)
	stipend := 800
	require.NoError(t, books.Edit(ctx, b.ID, db.BookEdit{Company: "Novapay", Title: "PFE Book 2027", Year: 2027, City: ptrS("Sfax"),
		Common: db.BookCommon{StartsOn: &start, StipendTND: &stipend, WorkMode: "hybrid"}}))
	assert.ErrorIs(t, books.Edit(ctx, "00000000-0000-4000-8000-000000000000", db.BookEdit{Company: "X", Title: "T", Year: 2027}), ErrNotFound)
	edited, err := jobs.GetByID(ctx, j1)
	require.NoError(t, err)
	assert.Equal(t, "Novapay", edited.Company)
	assert.Equal(t, start.Format("2006-01-02"), edited.StartsOn.Format("2006-01-02"))
	assert.Equal(t, 800, *edited.StipendTND)
	assert.Equal(t, "hybrid", *edited.WorkMode)
	assert.Equal(t, 6, *edited.DurationMonths, "a field left empty is not touched")
	assert.Equal(t, "Sfax", edited.Location)

	// Publishing: not a topic of another book, not while it is read.
	other := job("Ailleurs", "Shield Gate", "Tunis", "internship", "", time.Now().UTC())
	other.BookID = &shown.ID
	_, _, err = jobs.Upsert(ctx, other)
	require.NoError(t, err)
	ok, err := books.Publish(ctx, b.ID, []string{j1, anyID(t, store, "Ailleurs")}, admin, today)
	require.NoError(t, err)
	assert.False(t, ok)
	still, err := books.GetByID(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, db.BookDraft, still.Status, "nothing changes when a topic is refused")
	_, err = books.Publish(ctx, "00000000-0000-4000-8000-000000000000", []string{j1}, admin, today)
	assert.ErrorIs(t, err, ErrNotFound)

	ok, err = books.Publish(ctx, b.ID, []string{j1}, admin, today.AddDate(0, 0, 1))
	require.NoError(t, err)
	assert.True(t, ok)
	pub, err := books.AdminGet(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, db.BookPublished, pub.Status)
	assert.Equal(t, "", pub.ImportError)
	assert.Equal(t, today.AddDate(0, 0, 1).Format("2006-01-02"), pub.PublishedOn.Format("2006-01-02"))
	assert.Equal(t, 1, pub.Published)
	assert.Equal(t, 1, pub.Pending, "the topic not chosen still waits")
	shownJob, err := jobs.GetByID(ctx, j1)
	require.NoError(t, err)
	assert.Equal(t, db.ReviewPublished, shownJob.ReviewStatus)
	assert.NotNil(t, shownJob.ReviewedAt)
	_, total, err = books.List(ctx, today, 10, 0)
	require.NoError(t, err)
	assert.Equal(t, 2, total)

	// More topics later keep the first day; an edit no longer reaches a published topic.
	ok, err = books.Publish(ctx, b.ID, []string{j2}, admin, today.AddDate(0, 0, 9))
	require.NoError(t, err)
	assert.True(t, ok)
	pub, err = books.AdminGet(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, today.AddDate(0, 0, 1).Format("2006-01-02"), pub.PublishedOn.Format("2006-01-02"))
	require.NoError(t, books.Edit(ctx, b.ID, db.BookEdit{Company: "Autre nom", Title: "PFE Book 2027", Year: 2027}))
	kept, err := jobs.GetByID(ctx, j1)
	require.NoError(t, err)
	assert.Equal(t, "Novapay", kept.Company)

	// Archiving takes the book and its published topics away from students; restoring brings back the same ones.
	beforeArchive, err := books.AdminGet(ctx, b.ID)
	require.NoError(t, err)
	require.NoError(t, books.Archive(ctx, b.ID))
	arch, err := books.AdminGet(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, db.BookArchived, arch.Status)
	assert.Equal(t, 0, arch.Published)
	assert.Equal(t, beforeArchive.Published, arch.Archived)
	assert.Equal(t, beforeArchive.Pending, arch.Pending, "a topic that waits keeps waiting")
	_, total, err = books.List(ctx, today, 10, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, total, "students no longer see an archived book")
	gone, err := jobs.GetByID(ctx, j1)
	require.NoError(t, err)
	assert.Equal(t, db.ReviewArchived, gone.ReviewStatus)
	inAdmin, _, err := jobs.Search(ctx, db.JobFilter{Review: db.ReviewAny, Limit: 50})
	require.NoError(t, err)
	for _, j := range inAdmin {
		assert.NotEqual(t, j1, j.ID, "the admin's lists leave out the topics of an archived book")
	}
	changed, err := jobs.SetReview(ctx, j1, db.ReviewPublished, admin)
	require.NoError(t, err)
	assert.False(t, changed, "a topic of an archived book is not published alone")
	assert.ErrorIs(t, books.Archive(ctx, b.ID), ErrConflict, "an archived book is not archived twice")
	_, err = books.Publish(ctx, b.ID, []string{j1}, admin, today)
	assert.ErrorIs(t, err, ErrConflict, "an archived book is restored, not published")
	require.NoError(t, books.Unarchive(ctx, b.ID))
	back, err := books.AdminGet(ctx, b.ID)
	require.NoError(t, err)
	assert.Equal(t, db.BookPublished, back.Status)
	assert.Equal(t, beforeArchive.Published, back.Published)
	assert.Equal(t, 0, back.Archived)
	assert.Equal(t, beforeArchive.PublishedOn, back.PublishedOn, "the book keeps its first day")
	assert.ErrorIs(t, books.Unarchive(ctx, b.ID), ErrConflict)
	assert.ErrorIs(t, books.Archive(ctx, "00000000-0000-4000-8000-000000000000"), ErrNotFound)
	assert.ErrorIs(t, books.Unarchive(ctx, "00000000-0000-4000-8000-000000000000"), ErrNotFound)

	// A book never published goes with its PDF and its topics.
	d, err := books.CreateImported(ctx, &db.Book{Company: "Brouillon", Title: "T", Year: 2027, PublishedOn: today, Status: db.BookImporting},
		&db.BookFile{Filename: "b.pdf", Size: len(pdf), Data: pdf})
	require.NoError(t, err)
	_, err = books.Publish(ctx, d.ID, []string{j1}, admin, today)
	assert.ErrorIs(t, err, ErrConflict, "a book being read is not published")
	claimed, err := books.ClaimRetry(ctx, d.ID, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	assert.False(t, claimed, "a reading under way is left alone")
	claimed, err = books.ClaimRetry(ctx, d.ID, time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.True(t, claimed, "a reading stuck for too long is taken over")
	require.NoError(t, books.Finish(ctx, d.ID, db.BookFailed, db.BookErrAI))
	claimed, err = books.ClaimRetry(ctx, d.ID, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	assert.True(t, claimed, "a failed reading can be tried again")
	claimed, err = books.ClaimRetry(ctx, b.ID, time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.False(t, claimed, "a published book is not read again")
	draft := job("Sujet brouillon", "Brouillon", "Tunis", "internship", "", time.Now().UTC())
	draft.BookID, draft.ReviewStatus = &d.ID, db.ReviewPending
	_, _, err = jobs.Upsert(ctx, draft)
	require.NoError(t, err)
	draftID := anyID(t, store, "Sujet brouillon")
	require.NoError(t, books.Delete(ctx, d.ID))
	_, err = books.GetByID(ctx, d.ID)
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = books.GetFile(ctx, d.ID)
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = jobs.GetByID(ctx, draftID)
	assert.ErrorIs(t, err, ErrNotFound)
	assert.ErrorIs(t, books.Delete(ctx, d.ID), ErrNotFound)

	// A published book is deleted with every topic, published ones included.
	require.NoError(t, books.Delete(ctx, b.ID))
	_, err = books.GetByID(ctx, b.ID)
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = jobs.GetByID(ctx, j1)
	assert.ErrorIs(t, err, ErrNotFound)
}

// anyID finds an offer by title in any review state.
func anyID(t *testing.T, store *Store, title string) string {
	t.Helper()
	var id string
	require.NoError(t, store.Conn(context.Background()).QueryRow(context.Background(), `SELECT id::text FROM jobs WHERE title = $1`, title).Scan(&id), title)
	return id
}

func TestBookImportHealth(t *testing.T) {
	store := newTestStore(t)
	books := NewBookRepository(store)
	ctx := context.Background()
	mk := func(status, ago string) {
		_, err := store.Conn(ctx).Exec(ctx, `INSERT INTO pfe_books (company, title, year, published_on, status, updated_at) VALUES ('Acme', 'PFE book', 2027, current_date, $1, now() - $2::interval)`, status, ago)
		require.NoError(t, err)
	}
	mk("failed", "1 hour")
	mk("failed", "3 days")
	mk("importing", "2 hours")
	mk("importing", "1 minute")
	mk("draft", "1 hour")
	failed, stuck, err := books.ImportHealth(ctx, time.Now().Add(-24*time.Hour), time.Now().Add(-time.Hour))
	require.NoError(t, err)
	assert.Equal(t, 1, failed, "only the last day")
	assert.Equal(t, 1, stuck, "only a reading older than the limit")
}
