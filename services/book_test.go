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

func newBooks(books *mocks.BookRepository, jobs *mocks.JobRepository) *bookService {
	return &bookService{books: books, jobs: jobs, prefs: withPrefs(), now: func() time.Time { return fixedNow }}
}

var novapay = db.Book{ID: bookID, Company: "Novapay Systems", Title: "Novapay Systems : sujets PFE 2027", Year: 2027,
	PublishedOn: time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)}

func TestListBooks(t *testing.T) {
	var openOn time.Time
	var limit, offset int
	books := &mocks.BookRepository{ListFn: func(_ context.Context, on time.Time, l, o int) ([]*db.BookSummary, int, error) {
		openOn, limit, offset = on, l, o
		return []*db.BookSummary{{Book: novapay, OpenJobs: 12}, nil}, 23, nil
	}}
	jobs := &mocks.JobRepository{CountByBookFn: func(context.Context, db.JobFilter) (map[string]int, error) {
		return map[string]int{bookID: 4}, nil
	}}
	res, apiErr := newBooks(books, jobs).List(context.Background(), userID, api.BookListQuery{Page: 2})
	require.Nil(t, apiErr)
	assert.Equal(t, 23, res.Total)
	require.Len(t, res.Items, 1)
	b := res.Items[0]
	assert.Equal(t, 12, b.OpenJobs)
	assert.Equal(t, 4, b.ForYou)
	assert.Equal(t, "2026-11-18", b.PublishedOn)
	assert.Equal(t, day, openOn)
	assert.Equal(t, 12, limit)
	assert.Equal(t, 12, offset)
	assert.Equal(t, []string{"embedded"}, jobs.Filter.Topics, "for you uses the preferences")

	jobs.CountByBookFn = func(context.Context, db.JobFilter) (map[string]int, error) { return nil, errors.New("down") }
	_, apiErr = newBooks(books, jobs).List(context.Background(), userID, api.BookListQuery{})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)

	books.ListFn = func(context.Context, time.Time, int, int) ([]*db.BookSummary, int, error) {
		return nil, 0, errors.New("down")
	}
	_, apiErr = newBooks(books, jobs).List(context.Background(), userID, api.BookListQuery{})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)

	_, apiErr = newBooks(books, jobs).List(context.Background(), "u", api.BookListQuery{})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
}

func TestGetBook(t *testing.T) {
	closed := day.AddDate(0, 0, -1)
	books := &mocks.BookRepository{GetByIDFn: func(_ context.Context, id string) (*db.Book, error) {
		assert.Equal(t, bookID, id)
		b := novapay
		return &b, nil
	}}
	jobs := &mocks.JobRepository{SearchFn: func(_ context.Context, f db.JobFilter) ([]*db.JobSummary, int, error) {
		if f.Order == db.OrderBook {
			return []*db.JobSummary{{ID: "1"}, {ID: "2", ClosesOn: &closed}, {ID: "3", Saved: true}}, 3, nil
		}
		return nil, 2, nil
	}}
	res, apiErr := newBooks(books, jobs).Get(context.Background(), userID, "AAAAAAAA-BBBB-4CCC-8DDD-EEEEEEEEEEEE")
	require.Nil(t, apiErr)
	require.Len(t, res.Jobs, 3)
	assert.True(t, res.Jobs[2].Saved)
	assert.Equal(t, 2, res.OpenJobs, "the closed topic is listed but not counted")
	assert.Equal(t, 2, res.ForYou)
	list := jobs.Filters[0]
	assert.Nil(t, list.OpenOn, "closed topics are listed too")
	assert.Equal(t, userID, list.UserID)
	assert.Equal(t, bookID, jobs.Filters[1].BookID)
	assert.Equal(t, []string{"embedded"}, jobs.Filters[1].Topics)

	assert.False(t, res.HasPDF)
	books.HasFileFn = func(context.Context, string) (bool, error) { return true, nil }
	res, apiErr = newBooks(books, jobs).Get(context.Background(), userID, bookID)
	require.Nil(t, apiErr)
	assert.True(t, res.HasPDF, "the PDF kept by 9itchi can be opened")

	// A book the team is still checking does not exist for a student.
	for _, status := range []string{db.BookImporting, db.BookDraft, db.BookFailed} {
		books.GetByIDFn = func(context.Context, string) (*db.Book, error) {
			b := novapay
			b.Status = status
			return &b, nil
		}
		_, apiErr = newBooks(books, jobs).Get(context.Background(), userID, bookID)
		require.NotNil(t, apiErr, status)
		assert.Equal(t, http.StatusNotFound, apiErr.Code, status)
	}

	books.GetByIDFn = func(context.Context, string) (*db.Book, error) { return nil, repositories.ErrNotFound }
	_, apiErr = newBooks(books, jobs).Get(context.Background(), userID, bookID)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusNotFound, apiErr.Code)

	_, apiErr = newBooks(books, jobs).Get(context.Background(), userID, "book")
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
}

func TestCreateBook(t *testing.T) {
	books := &mocks.BookRepository{CreateFn: func(_ context.Context, b *db.Book) (*db.Book, error) {
		out := *b
		out.ID = bookID
		return &out, nil
	}}
	res, apiErr := newBooks(books, &mocks.JobRepository{}).Create(context.Background(), api.CreateBookRequest{
		Company: " Novapay Systems ", Sector: ptr("  "), City: ptr(" Sfax "), Title: "Sujets PFE 2027", Year: 2027, PublishedOn: "2026-11-18",
		PdfURL: ptr("https://cdn.example/novapay.pdf"), Pages: ptr(24),
	})
	require.Nil(t, apiErr)
	assert.Equal(t, bookID, res.ID)
	c := books.Created
	assert.Equal(t, "Novapay Systems", c.Company)
	assert.Nil(t, c.Sector, "blank becomes null")
	assert.Equal(t, "Sfax", *c.City)
	assert.Equal(t, 24, *c.Pages)

	_, apiErr = newBooks(books, &mocks.JobRepository{}).Create(context.Background(), api.CreateBookRequest{Company: " ", Title: "T", PublishedOn: "2026-11-18"})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)

	_, apiErr = newBooks(books, &mocks.JobRepository{}).Create(context.Background(), api.CreateBookRequest{Company: "C", Title: "T", PublishedOn: "18/11"})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)

	books.CreateFn = func(context.Context, *db.Book) (*db.Book, error) { return nil, errors.New("down") }
	_, apiErr = newBooks(books, &mocks.JobRepository{}).Create(context.Background(), api.CreateBookRequest{Company: "C", Title: "T", PublishedOn: "2026-11-18"})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}
