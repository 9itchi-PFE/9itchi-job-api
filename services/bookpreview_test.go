package services

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"9itchi-job-api/models/db"
	"9itchi-job-api/repositories"
	"9itchi-job-api/services/mocks"
)

type fakeDrawer struct {
	calls int
	err   error
}

func (f *fakeDrawer) Fit(_ context.Context, pdf []byte, page, w, h int) ([]byte, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return []byte{byte(page), byte(w), byte(h - 255), pdf[0]}, nil
}

func TestBookPreview(t *testing.T) {
	const id = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	book, page := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", 9
	job := &db.Job{ID: id, ReviewStatus: db.ReviewPublished, BookID: &book, PdfPage: &page}
	jobs := &mocks.JobRepository{GetByIDFn: func(context.Context, string) (*db.Job, error) { return job, nil }}
	books := &mocks.BookRepository{
		GetByIDFn: func(context.Context, string) (*db.Book, error) {
			return &db.Book{ID: book, Status: db.BookPublished}, nil
		},
		GetFileFn: func(context.Context, string) (*db.BookFile, error) { return &db.BookFile{Data: []byte{7}}, nil },
	}
	pages := &fakeDrawer{}
	s := NewBookPreviewService(jobs, books, pages)

	png, apiErr := s.Page(context.Background(), id)
	require.Nil(t, apiErr)
	assert.Equal(t, []byte{9, previewW, previewH - 255, 7}, png, "the topic's page, drawn small")
	_, apiErr = s.Page(context.Background(), id)
	require.Nil(t, apiErr)
	assert.Equal(t, 1, pages.calls, "drawn once, then kept")
}

func TestBookPreviewErrors(t *testing.T) {
	const id = "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	book, page, zero := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", 3, 0
	published := func(b *string, p *int) *db.Job {
		return &db.Job{ID: id, ReviewStatus: db.ReviewPublished, BookID: b, PdfPage: p}
	}
	for name, tc := range map[string]struct {
		id      string
		job     *db.Job
		jobErr  error
		book    *db.Book
		file    *db.BookFile
		fileErr error
		pages   PageRenderer
		code    int
	}{
		"bad id":        {id: "nope", code: 404},
		"no job":        {id: id, jobErr: repositories.ErrNotFound, code: 404},
		"job db down":   {id: id, jobErr: errors.New("down"), code: 500},
		"hidden":        {id: id, job: &db.Job{ReviewStatus: db.ReviewHidden, BookID: &book, PdfPage: &page}, code: 404},
		"not from book": {id: id, job: published(nil, &page), code: 404},
		"no page":       {id: id, job: published(&book, nil), code: 404},
		"page zero":     {id: id, job: published(&book, &zero), code: 404},
		"book draft":    {id: id, job: published(&book, &page), book: &db.Book{ID: book, Status: db.BookDraft}, code: 404},
		"no mutool":     {id: id, job: published(&book, &page), book: &db.Book{ID: book}, code: 503},
		"no file":       {id: id, job: published(&book, &page), book: &db.Book{ID: book}, fileErr: repositories.ErrNotFound, pages: &fakeDrawer{}, code: 404},
		"draw fails":    {id: id, job: published(&book, &page), book: &db.Book{ID: book}, file: &db.BookFile{Data: []byte{1}}, pages: &fakeDrawer{err: errors.New("x")}, code: 500},
	} {
		jobs := &mocks.JobRepository{GetByIDFn: func(context.Context, string) (*db.Job, error) { return tc.job, tc.jobErr }}
		books := &mocks.BookRepository{
			GetByIDFn: func(context.Context, string) (*db.Book, error) { return tc.book, nil },
			GetFileFn: func(context.Context, string) (*db.BookFile, error) { return tc.file, tc.fileErr },
		}
		_, apiErr := NewBookPreviewService(jobs, books, tc.pages).Page(context.Background(), tc.id)
		require.NotNil(t, apiErr, name)
		assert.Equal(t, tc.code, apiErr.Code, name)
	}
}
