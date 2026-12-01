package services

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"9itchi-job-api/internal/testpdf"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/pkg/ai"
	"9itchi-job-api/repositories"
	"9itchi-job-api/services/mocks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const bookAdmin = "00000000-0000-4000-8000-000000000001"

type fakeBookAI struct {
	calls []ai.BookRequest
	reply func(n int, req ai.BookRequest) (*ai.Book, error)
}

func (f *fakeBookAI) ExtractBook(_ context.Context, req ai.BookRequest) (*ai.Book, error) {
	f.calls = append(f.calls, req)
	return f.reply(len(f.calls), req)
}

type bookEnv struct {
	svc   *bookAdminService
	books *mocks.BookRepository
	jobs  *mocks.JobRepository
	ai    *fakeBookAI
	file  *db.BookFile
}

func intp(n int) *int { return &n }

func newBookEnv() *bookEnv {
	e := &bookEnv{books: &mocks.BookRepository{}, jobs: &mocks.JobRepository{}, ai: &fakeBookAI{}}
	e.books.CreateImportedFn = func(_ context.Context, b *db.Book, f *db.BookFile) (*db.Book, error) {
		out := *b
		out.ID = bookID
		e.file = f
		return &out, nil
	}
	e.books.AdminGetFn = func(_ context.Context, id string) (*db.AdminBook, error) {
		if id != bookID {
			return nil, repositories.ErrNotFound
		}
		name := "novapay.pdf"
		return &db.AdminBook{Book: db.Book{ID: bookID, Company: "Novapay", Title: "PFE book 2027", Year: 2027, Status: db.BookDraft}, Filename: &name, Pending: 2}, nil
	}
	e.jobs.UpsertFn = func(context.Context, *db.Job) (bool, bool, error) { return true, false, nil }
	e.jobs.GetByHashFn = func(context.Context, string) (*db.Job, error) { return nil, repositories.ErrNotFound }
	e.ai.reply = func(int, ai.BookRequest) (*ai.Book, error) {
		return &ai.Book{Company: "Novapay Systems", Title: "PFE Book 2027", Sector: "Fintech", City: "Sfax", Summary: "Douze sujets.", Year: intp(2027),
			Topics: []ai.BookTopic{
				{Ref: "NP-01", Page: intp(2), Places: intp(2), Title: "Synchronisation hors ligne", Description: "Tu conçois un module.",
					Skills: []string{"Kotlin"}, Topic: "mobile", DurationMonths: intp(6), StartsOn: "2027-02-03", ApplyEmail: "pfe@novapay.example"},
				{Ref: "NP-02", Page: intp(3), Title: "Détection de fraude", Location: "Tunis", Topic: "data"},
				{Ref: "np-02", Title: "Détection de fraude"},
				{Ref: "NP-03", Title: strings.Repeat("x", 400)},
			}}, nil
	}
	e.svc = &bookAdminService{books: e.books, jobs: e.jobs, ai: e.ai, frontendURL: "https://app.example",
		now: func() time.Time { return fixedNow }, background: func(fn func(ctx context.Context)) { fn(context.Background()) }}
	return e
}

func TestImportBook(t *testing.T) {
	ctx := context.Background()
	pdf := testpdf.Build("PFE Book 2027\nNovapay Systems", "Sujet NP-01\nSynchronisation hors ligne", "Sujet NP-02")

	t.Run("the PDF is kept, read, and its topics wait for a check", func(t *testing.T) {
		e := newBookEnv()
		res, apiErr := e.svc.Import(ctx, bookAdmin, `C:\docs\novapay_pfe-2027.pdf`, pdf, "")
		require.Nil(t, apiErr)
		assert.Equal(t, bookID, res.ID)
		created := e.file
		require.NotNil(t, created)
		assert.Equal(t, "novapay_pfe-2027.pdf", created.Filename)
		assert.Equal(t, len(pdf), created.Size)
		require.Len(t, e.ai.calls, 1)
		assert.Equal(t, "", e.ai.calls[0].Company, "a company taken from the file's name is not given to the AI as a fact")
		assert.Equal(t, []int{1, 2, 3}, []int{e.ai.calls[0].Pages[0].Page, e.ai.calls[0].Pages[1].Page, e.ai.calls[0].Pages[2].Page})
		assert.Equal(t, "Novapay Systems", e.books.Meta.Company)
		assert.Equal(t, "Sfax", *e.books.Meta.City)
		assert.Equal(t, 2027, e.books.Meta.Year)
		require.Len(t, e.jobs.Upserted, 2, "a topic said twice is kept once, one written badly is left out")
		first, second := e.jobs.Upserted[0], e.jobs.Upserted[1]
		assert.Equal(t, db.ReviewPending, first.ReviewStatus, "nothing reaches students before the check")
		assert.Equal(t, db.OriginBook, first.Origin)
		assert.Equal(t, "Novapay Systems", first.Company)
		assert.Equal(t, bookID, *first.BookID)
		assert.Equal(t, "NP-01", *first.Ref)
		assert.Equal(t, 2, *first.PdfPage)
		assert.Equal(t, "https://app.example/books/"+bookID, first.SourceURL)
		assert.Equal(t, "Sfax", first.Location, "the book's city when the topic names none")
		assert.Equal(t, "Tunis", second.Location)
		assert.Equal(t, [2]string{db.BookDraft, ""}, e.books.Finished)
	})

	t.Run("a company given by the admin stays", func(t *testing.T) {
		e := newBookEnv()
		_, apiErr := e.svc.Import(ctx, bookAdmin, "book.pdf", pdf, " Novapay ")
		require.Nil(t, apiErr)
		assert.Equal(t, "Novapay", e.ai.calls[0].Company)
		assert.Equal(t, "", e.books.Meta.Company, "SetMeta keeps the stored company")
		assert.Equal(t, "Novapay", e.jobs.Upserted[0].Company)
	})

	t.Run("how a reading can end", func(t *testing.T) {
		e := newBookEnv()
		e.ai.reply = func(int, ai.BookRequest) (*ai.Book, error) { return nil, ai.ErrUnavailable }
		_, apiErr := e.svc.Import(ctx, bookAdmin, "book.pdf", pdf, "")
		require.Nil(t, apiErr, "the import itself is accepted: the failure is on the book")
		assert.Equal(t, [2]string{db.BookFailed, db.BookErrAI}, e.books.Finished)
		assert.Empty(t, e.jobs.Upserted)

		e = newBookEnv()
		e.ai.reply = func(int, ai.BookRequest) (*ai.Book, error) { return &ai.Book{Company: "Acme"}, nil }
		_, apiErr = e.svc.Import(ctx, bookAdmin, "book.pdf", pdf, "")
		require.Nil(t, apiErr)
		assert.Equal(t, [2]string{db.BookFailed, db.BookErrNoTopics}, e.books.Finished)

		e = newBookEnv()
		e.jobs.UpsertFn = func(context.Context, *db.Job) (bool, bool, error) { return false, false, errors.New("db down") }
		_, _ = e.svc.Import(ctx, bookAdmin, "book.pdf", pdf, "")
		assert.Equal(t, [2]string{db.BookFailed, db.BookErrStorage}, e.books.Finished)

		// The same book imported twice: its topics stay with the first book.
		e = newBookEnv()
		other := "99999999-9999-4999-8999-999999999999"
		e.jobs.GetByHashFn = func(context.Context, string) (*db.Job, error) { return &db.Job{ID: "j", BookID: &other}, nil }
		_, _ = e.svc.Import(ctx, bookAdmin, "book.pdf", pdf, "")
		assert.Equal(t, [2]string{db.BookFailed, db.BookErrKnown}, e.books.Finished)
		assert.Empty(t, e.jobs.Upserted, "an offer known elsewhere is not moved into this book")

		// A reading tried again finds its own topics and keeps them.
		e = newBookEnv()
		own := bookID
		e.jobs.GetByHashFn = func(context.Context, string) (*db.Job, error) { return &db.Job{ID: "j", BookID: &own}, nil }
		_, _ = e.svc.Import(ctx, bookAdmin, "book.pdf", pdf, "")
		assert.Equal(t, [2]string{db.BookDraft, ""}, e.books.Finished)

		e = newBookEnv()
		e.jobs.GetByHashFn = func(context.Context, string) (*db.Job, error) { return nil, errors.New("db down") }
		_, _ = e.svc.Import(ctx, bookAdmin, "book.pdf", pdf, "")
		assert.Equal(t, [2]string{db.BookFailed, db.BookErrStorage}, e.books.Finished)

		e = newBookEnv()
		e.books.MetaErr = errors.New("db down")
		_, _ = e.svc.Import(ctx, bookAdmin, "book.pdf", pdf, "")
		assert.Equal(t, [2]string{db.BookFailed, db.BookErrStorage}, e.books.Finished)
	})

	t.Run("what is refused", func(t *testing.T) {
		e := newBookEnv()
		for name, tc := range map[string]struct {
			admin string
			data  []byte
			code  int
		}{
			"no admin":   {"x", pdf, http.StatusBadRequest},
			"no file":    {bookAdmin, nil, http.StatusBadRequest},
			"not a pdf":  {bookAdmin, []byte("PK\x03\x04"), http.StatusBadRequest},
			"too large":  {bookAdmin, make([]byte, api.MaxBookPDF+1), http.StatusRequestEntityTooLarge},
			"only scans": {bookAdmin, testpdf.Build("", ""), http.StatusUnprocessableEntity},
		} {
			_, apiErr := e.svc.Import(ctx, tc.admin, "book.pdf", tc.data, "")
			require.NotNil(t, apiErr, name)
			assert.Equal(t, tc.code, apiErr.Code, name)
		}
		_, apiErr := e.svc.Import(ctx, bookAdmin, "book.pdf", pdf, strings.Repeat("x", 201))
		require.NotNil(t, apiErr)
		assert.Nil(t, e.file, "nothing is stored for a refused import")

		e.books.CreateImportedFn = func(context.Context, *db.Book, *db.BookFile) (*db.Book, error) { return nil, errors.New("db down") }
		_, apiErr = e.svc.Import(ctx, bookAdmin, "book.pdf", pdf, "")
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
		assert.Empty(t, e.ai.calls)
	})
}

func TestPageRuns(t *testing.T) {
	runs, partial := pageRuns([]string{"aaaa", "", "bbbb", "cc", strings.Repeat("é", 10)}, 8, 10)
	assert.False(t, partial)
	require.Len(t, runs, 3)
	assert.Equal(t, []ai.BookPage{{Page: 1, Text: "aaaa"}, {Page: 3, Text: "bbbb"}}, runs[0], "an empty page is skipped and keeps its number")
	assert.Equal(t, []ai.BookPage{{Page: 4, Text: "cc"}}, runs[1])
	assert.Equal(t, "éééé", runs[2][0].Text, "a long page is cut on a character")

	runs, partial = pageRuns([]string{"aaaa", "bbbb", "cccc", "dddd"}, 4, 2)
	assert.True(t, partial, "the pages after the last run are not read")
	assert.Len(t, runs, 2)

	runs, partial = pageRuns([]string{"", " "}, 8, 2)
	assert.Empty(t, runs)
	assert.False(t, partial)
}

func TestLongBookIsReadInRunsAndSaysWhenItStops(t *testing.T) {
	e := newBookEnv()
	page := strings.Repeat("Sujet de stage. ", runBytes/16)
	pages := make([]string, maxRuns+2)
	for i := range pages {
		pages[i] = page
	}
	e.ai.reply = func(n int, req ai.BookRequest) (*ai.Book, error) {
		return &ai.Book{Topics: []ai.BookTopic{{Ref: "S-" + strconv.Itoa(n), Title: "Sujet " + strconv.Itoa(n), Page: intp(req.Pages[0].Page)}}}, nil
	}
	status, code := e.svc.extract(context.Background(), &db.Book{ID: bookID, Company: "Acme"}, pages, true)
	assert.Equal(t, db.BookDraft, status)
	assert.Equal(t, db.BookErrPartial, code)
	assert.Len(t, e.ai.calls, maxRuns)
	assert.Len(t, e.jobs.Upserted, maxRuns)
}

func TestGetAdminBook(t *testing.T) {
	ctx := context.Background()
	e := newBookEnv()
	six, mode := 6, "hybrid"
	start := time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC)
	e.books.TopicsFn = func(_ context.Context, id string, _ int) ([]*db.BookTopic, error) {
		assert.Equal(t, bookID, id)
		return []*db.BookTopic{
			{ID: "j1", Title: "A", Skills: []string{"Kotlin"}, SubjectLen: minSubject, ReviewStatus: db.ReviewPending, Location: "Sfax", StartsOn: &start, DurationMonths: &six, WorkMode: &mode},
			{ID: "j2", Title: "B", Skills: nil, SubjectLen: 500, ReviewStatus: db.ReviewPending, Location: "Tunis", StartsOn: &start, DurationMonths: &six, WorkMode: &mode},
			{ID: "j3", Title: "C", Skills: []string{"Go"}, SubjectLen: 10, ReviewStatus: db.ReviewPublished, Location: "Sousse"},
		}, nil
	}
	res, apiErr := e.svc.Get(ctx, strings.ToUpper(bookID))
	require.Nil(t, apiErr)
	assert.Equal(t, db.BookDraft, res.Status)
	assert.True(t, res.HasPDF)
	assert.Equal(t, 2, res.Counts.Pending)
	require.Len(t, res.Topics, 3)
	assert.True(t, res.Topics[0].Ready)
	assert.False(t, res.Topics[1].Ready, "no skill named")
	assert.Equal(t, []string{}, res.Topics[1].Skills)
	assert.False(t, res.Topics[2].Ready, "subject too short")
	require.NotNil(t, res.Common)
	assert.Equal(t, "", res.Common.Location, "the topics to publish differ: left empty")
	assert.Equal(t, "2027-02-03", res.Common.StartsOn)
	assert.Equal(t, 6, *res.Common.DurationMonths)
	assert.Equal(t, "hybrid", res.Common.WorkMode)
	assert.Nil(t, res.Common.StipendTND)

	_, apiErr = e.svc.Get(ctx, "x")
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	_, apiErr = e.svc.Get(ctx, "99999999-9999-4999-8999-999999999999")
	assert.Equal(t, http.StatusNotFound, apiErr.Code)
	e.books.TopicsFn = func(context.Context, string, int) ([]*db.BookTopic, error) { return nil, errors.New("db down") }
	_, apiErr = e.svc.Get(ctx, bookID)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)

	var asked [3]any
	var searched string
	e.books.AdminListFn = func(_ context.Context, status, search string, limit, offset int) ([]*db.AdminBook, int, error) {
		asked, searched = [3]any{status, limit, offset}, search
		return []*db.AdminBook{{Book: db.Book{ID: bookID, Status: db.BookImporting}}, nil}, 41, nil
	}
	counts := map[string]int{"published": 40, "importing": 1}
	e.books.AdminCountsFn = func(context.Context) (map[string]int, error) { return counts, nil }
	list, apiErr := e.svc.List(ctx, api.AdminBookListQuery{})
	require.Nil(t, apiErr)
	assert.Equal(t, [3]any{"", maxAdminBooks, 0}, asked, "without page, every book")
	require.Len(t, list.Items, 1)
	assert.Equal(t, db.BookImporting, list.Items[0].Status)
	assert.False(t, list.Items[0].HasPDF)
	assert.Equal(t, 41, list.Total)
	assert.Equal(t, counts, list.Counts)
	list, apiErr = e.svc.List(ctx, api.AdminBookListQuery{Status: "published", Page: 3})
	require.Nil(t, apiErr)
	assert.Equal(t, [3]any{"published", adminBooksPage, 2 * adminBooksPage}, asked)
	assert.Equal(t, 3, list.Page)
	assert.Equal(t, adminBooksPage, list.PageSize)
	_, apiErr = e.svc.List(ctx, api.AdminBookListQuery{Page: 2, PageSize: 50})
	require.Nil(t, apiErr)
	assert.Equal(t, [3]any{"", 50, 50}, asked)
	_, apiErr = e.svc.List(ctx, api.AdminBookListQuery{Page: 1, Q: "  Société   Générale "})
	require.Nil(t, apiErr)
	assert.Equal(t, "Société Générale", searched, "the search is trimmed, its spaces folded")

	e.books.AdminCountsFn = func(context.Context) (map[string]int, error) { return nil, errors.New("db down") }
	_, apiErr = e.svc.List(ctx, api.AdminBookListQuery{})
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
	e.books.AdminListFn = func(context.Context, string, string, int, int) ([]*db.AdminBook, int, error) {
		return nil, 0, errors.New("db down")
	}
	_, apiErr = e.svc.List(ctx, api.AdminBookListQuery{})
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}

func TestEditBook(t *testing.T) {
	ctx := context.Background()
	e := newBookEnv()
	var got db.BookEdit
	e.books.EditFn = func(_ context.Context, id string, edit db.BookEdit) error {
		if id != bookID {
			return repositories.ErrNotFound
		}
		got = edit
		return nil
	}
	city := " Sfax "
	req := api.EditBookRequest{Company: " Novapay Systems ", City: &city, Title: "PFE Book 2027", Year: 2027,
		Topics: &api.BookCommon{StartsOn: "2027-02-03", StipendTND: intp(800), WorkMode: "hybrid", Location: " Sfax "}}
	_, apiErr := e.svc.Edit(ctx, bookID, req)
	require.Nil(t, apiErr)
	assert.Equal(t, "Novapay Systems", got.Company)
	assert.Equal(t, "Sfax", *got.City)
	assert.Nil(t, got.Sector)
	assert.Equal(t, "Sfax", got.Common.Location)
	assert.Equal(t, "2027-02-03", got.Common.StartsOn.Format("2006-01-02"))
	assert.Nil(t, got.Common.ClosesOn, "an empty field leaves the topics as they are")
	assert.Equal(t, 800, *got.Common.StipendTND)
	assert.Equal(t, "hybrid", got.Common.WorkMode)

	req.Topics = nil
	_, apiErr = e.svc.Edit(ctx, bookID, req)
	require.Nil(t, apiErr)
	assert.Equal(t, db.BookCommon{}, got.Common)

	for name, bad := range map[string]api.EditBookRequest{
		"blank company": {Company: " ", Title: "T", Year: 2027},
		"bad day":       {Company: "C", Title: "T", Year: 2027, Topics: &api.BookCommon{StartsOn: "03/02/2027"}},
		"bad mode":      {Company: "C", Title: "T", Year: 2027, Topics: &api.BookCommon{WorkMode: "moon"}},
	} {
		_, apiErr = e.svc.Edit(ctx, bookID, bad)
		require.NotNil(t, apiErr, name)
		assert.Equal(t, http.StatusBadRequest, apiErr.Code, name)
	}
	_, apiErr = e.svc.Edit(ctx, "x", req)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	_, apiErr = e.svc.Edit(ctx, "99999999-9999-4999-8999-999999999999", req)
	assert.Equal(t, http.StatusNotFound, apiErr.Code)
	e.books.EditFn = func(context.Context, string, db.BookEdit) error { return errors.New("db down") }
	_, apiErr = e.svc.Edit(ctx, bookID, req)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}

func TestPublishBook(t *testing.T) {
	ctx := context.Background()
	const j1, j2 = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	e := newBookEnv()
	var ids []string
	var by string
	var on time.Time
	result, failure := true, error(nil)
	e.books.PublishFn = func(_ context.Context, _ string, jobIDs []string, admin string, day time.Time) (bool, error) {
		ids, by, on = jobIDs, admin, day
		return result, failure
	}
	_, apiErr := e.svc.Publish(ctx, bookAdmin, bookID, api.PublishBookRequest{JobIDs: []string{strings.ToUpper(j1), j2, j1}})
	require.Nil(t, apiErr)
	assert.Equal(t, []string{j1, j2}, ids, "each topic once")
	assert.Equal(t, bookAdmin, by)
	assert.Equal(t, fixedNow.UTC().Truncate(24*time.Hour), on)

	result = false
	_, apiErr = e.svc.Publish(ctx, bookAdmin, bookID, api.PublishBookRequest{JobIDs: []string{j1}})
	assert.Equal(t, http.StatusBadRequest, apiErr.Code, "a topic of another book")
	result = true
	for err, code := range map[error]int{repositories.ErrNotFound: http.StatusNotFound, repositories.ErrConflict: http.StatusConflict,
		errors.New("db down"): http.StatusInternalServerError} {
		failure = err
		_, apiErr = e.svc.Publish(ctx, bookAdmin, bookID, api.PublishBookRequest{JobIDs: []string{j1}})
		require.NotNil(t, apiErr)
		assert.Equal(t, code, apiErr.Code)
	}
	for name, call := range map[string]func() *int{
		"no topic": func() *int { _, a := e.svc.Publish(ctx, bookAdmin, bookID, api.PublishBookRequest{}); return &a.Code },
		"bad topic": func() *int {
			_, a := e.svc.Publish(ctx, bookAdmin, bookID, api.PublishBookRequest{JobIDs: []string{"x"}})
			return &a.Code
		},
		"bad book": func() *int {
			_, a := e.svc.Publish(ctx, bookAdmin, "x", api.PublishBookRequest{JobIDs: []string{j1}})
			return &a.Code
		},
		"bad admin": func() *int {
			_, a := e.svc.Publish(ctx, "x", bookID, api.PublishBookRequest{JobIDs: []string{j1}})
			return &a.Code
		},
	} {
		assert.Equal(t, http.StatusBadRequest, *call(), name)
	}
}

func TestDeleteRetryAndFileOfABook(t *testing.T) {
	ctx := context.Background()
	e := newBookEnv()
	failure := error(nil)
	e.books.DeleteFn = func(context.Context, string) error { return failure }
	assert.Nil(t, e.svc.Delete(ctx, bookID))
	for err, code := range map[error]int{repositories.ErrNotFound: http.StatusNotFound, errors.New("db down"): http.StatusInternalServerError} {
		failure = err
		assert.Equal(t, code, e.svc.Delete(ctx, bookID).Code)
	}
	assert.Equal(t, http.StatusBadRequest, e.svc.Delete(ctx, "x").Code)

	pdf := testpdf.Build("Sujet NP-01")
	stored := db.Book{ID: bookID, Company: "novapay", Status: db.BookFailed}
	e.books.GetByIDFn = func(_ context.Context, id string) (*db.Book, error) {
		if id != bookID {
			return nil, repositories.ErrNotFound
		}
		b := stored
		return &b, nil
	}
	hasFile := true
	e.books.GetFileFn = func(context.Context, string) (*db.BookFile, error) {
		if !hasFile {
			return nil, repositories.ErrNotFound
		}
		return &db.BookFile{BookID: bookID, Filename: "novapay.pdf", Size: len(pdf), Data: pdf}, nil
	}
	claimed := true
	var stuck time.Time
	e.books.ClaimRetryFn = func(_ context.Context, _ string, before time.Time) (bool, error) {
		stuck = before
		return claimed, nil
	}
	_, apiErr := e.svc.Retry(ctx, bookID)
	require.Nil(t, apiErr)
	assert.Equal(t, fixedNow.Add(-stuckAfter), stuck)
	require.Len(t, e.ai.calls, 1)
	assert.Equal(t, "", e.ai.calls[0].Company, "still the file's name: the AI may name the company")
	assert.Equal(t, [2]string{db.BookDraft, ""}, e.books.Finished)

	stored.Company = "Novapay Systems"
	_, apiErr = e.svc.Retry(ctx, bookID)
	require.Nil(t, apiErr)
	assert.Equal(t, "Novapay Systems", e.ai.calls[1].Company, "a company the admin wrote stays")

	claimed = false
	_, apiErr = e.svc.Retry(ctx, bookID)
	assert.Equal(t, http.StatusConflict, apiErr.Code)
	assert.Len(t, e.ai.calls, 2, "a book being read is not read twice")
	_, apiErr = e.svc.Retry(ctx, "99999999-9999-4999-8999-999999999999")
	assert.Equal(t, http.StatusNotFound, apiErr.Code)
	_, apiErr = e.svc.Retry(ctx, "x")
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)

	// The PDF: the team reads any book's, a student only a published book's.
	f, apiErr := e.svc.File(ctx, bookID, false)
	require.Nil(t, apiErr)
	assert.Equal(t, "novapay.pdf", f.Filename)
	_, apiErr = e.svc.File(ctx, bookID, true)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusNotFound, apiErr.Code, "a book not published does not exist for a student")
	stored.Status = db.BookPublished
	_, apiErr = e.svc.File(ctx, bookID, true)
	assert.Nil(t, apiErr)
	hasFile = false
	_, apiErr = e.svc.File(ctx, bookID, true)
	assert.Equal(t, http.StatusNotFound, apiErr.Code)
	_, apiErr = e.svc.Retry(ctx, bookID)
	assert.Equal(t, http.StatusNotFound, apiErr.Code)
	_, apiErr = e.svc.File(ctx, "x", false)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
}

func TestNames(t *testing.T) {
	assert.Equal(t, "novapay pfe 2027", stem(`C:\docs\novapay_pfe-2027.pdf`))
	assert.Equal(t, "PFE book", stem(".pdf"))
	assert.Equal(t, "a b.pdf", cleanName("../../a\" b\n.pdf"))
	assert.Equal(t, "book.pdf", cleanName(""))
}

func TestImportBookWaitsForAReadingSlot(t *testing.T) {
	ctx := context.Background()
	pdf := testpdf.Build("PFE Book 2027\nNovapay Systems", "Sujet NP-01\nSynchronisation hors ligne")

	t.Run("with a free slot the reading starts, and its start is recorded", func(t *testing.T) {
		e := newBookEnv()
		e.svc.slots, e.svc.queueWait = make(chan struct{}, 1), time.Second
		_, apiErr := e.svc.Import(ctx, bookAdmin, "novapay.pdf", pdf, "")
		require.Nil(t, apiErr)
		assert.Equal(t, 1, e.books.Touched)
		assert.Len(t, e.ai.calls, 1)
		assert.Empty(t, e.svc.slots, "the slot is given back")
	})

	t.Run("when every slot stays taken the book fails and can be read again", func(t *testing.T) {
		e := newBookEnv()
		e.svc.slots, e.svc.queueWait = make(chan struct{}, 1), 10*time.Millisecond
		e.svc.slots <- struct{}{}
		_, apiErr := e.svc.Import(ctx, bookAdmin, "novapay.pdf", pdf, "")
		require.Nil(t, apiErr)
		assert.Empty(t, e.ai.calls, "nothing is sent to ai-api")
		assert.Zero(t, e.books.Touched)
		assert.Equal(t, [2]string{db.BookFailed, db.BookErrAI}, e.books.Finished)
	})
}

func TestBooksHealth(t *testing.T) {
	e := newBookEnv()
	var since, before time.Time
	e.books.ImportHealthFn = func(_ context.Context, failedSince, stuckBefore time.Time) (int, int, error) {
		since, before = failedSince, stuckBefore
		return 2, 1, nil
	}
	h, apiErr := e.svc.Health(context.Background())
	require.Nil(t, apiErr)
	assert.Equal(t, api.BooksHealthResponse{FailedLast24h: 2, Stuck: 1}, *h)
	assert.Equal(t, fixedNow.Add(-24*time.Hour), since)
	assert.Equal(t, fixedNow.Add(-stuckAfter), before, "stuck: what « Réessayer » may take over")

	e.books.ImportHealthFn = func(context.Context, time.Time, time.Time) (int, int, error) { return 0, 0, errors.New("db down") }
	_, apiErr = e.svc.Health(context.Background())
	require.NotNil(t, apiErr)
	assert.Equal(t, 500, apiErr.Code)
}

func TestArchiveAndUnarchiveABook(t *testing.T) {
	ctx := context.Background()
	e := newBookEnv()
	var archived, restored string
	failure := error(nil)
	e.books.ArchiveFn = func(_ context.Context, id string) error { archived = id; return failure }
	e.books.UnarchiveFn = func(_ context.Context, id string) error { restored = id; return failure }
	e.books.AdminGetFn = func(_ context.Context, id string) (*db.AdminBook, error) {
		return &db.AdminBook{Book: db.Book{ID: id, Company: "Novapay", Status: db.BookArchived}, Archived: 12}, nil
	}

	b, apiErr := e.svc.Archive(ctx, strings.ToUpper(bookID))
	require.Nil(t, apiErr)
	assert.Equal(t, bookID, archived, "the id is lower-cased")
	assert.Equal(t, db.BookArchived, b.Status)
	assert.Equal(t, 12, b.Counts.Archived)
	_, apiErr = e.svc.Unarchive(ctx, bookID)
	require.Nil(t, apiErr)
	assert.Equal(t, bookID, restored)

	for err, code := range map[error]int{repositories.ErrNotFound: http.StatusNotFound, repositories.ErrConflict: http.StatusConflict,
		errors.New("db down"): http.StatusInternalServerError} {
		failure = err
		_, a := e.svc.Archive(ctx, bookID)
		assert.Equal(t, code, a.Code)
		_, a = e.svc.Unarchive(ctx, bookID)
		assert.Equal(t, code, a.Code)
	}
	_, apiErr = e.svc.Archive(ctx, "x")
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	_, apiErr = e.svc.Unarchive(ctx, "x")
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
}
