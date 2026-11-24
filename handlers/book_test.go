package handlers

import (
	"context"
	"net/http"
	"testing"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"

	"github.com/stretchr/testify/assert"
)

type mockBookService struct {
	listQ   api.BookListQuery
	created api.CreateBookRequest
}

func (m *mockBookService) List(_ context.Context, _ string, q api.BookListQuery) (*api.BookListResponse, *models.ApiError) {
	m.listQ = q
	return &api.BookListResponse{Items: []api.BookResponse{{ID: "b", Company: "Novapay"}}, Total: 1, Page: 1, PageSize: 12}, nil
}

func (m *mockBookService) Get(_ context.Context, _, id string) (*api.BookResponse, *models.ApiError) {
	if id == "missing" {
		return nil, &models.ApiError{Code: 404, Error: assert.AnError}
	}
	return &api.BookResponse{ID: id, Jobs: []api.JobSummaryResponse{{ID: "j"}}}, nil
}

func (m *mockBookService) Create(_ context.Context, r api.CreateBookRequest) (*api.BookResponse, *models.ApiError) {
	m.created = r
	return &api.BookResponse{ID: "b", Company: r.Company}, nil
}

func TestBookHandlers(t *testing.T) {
	m := &mockBookService{}
	w := do(ListBooks(m), http.MethodGet, "/books?page=2&page_size=6", "/books", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 2, m.listQ.Page)
	assert.NotContains(t, w.Body.String(), `"jobs"`, "lists carry no topics")

	w = do(ListBooks(m), http.MethodGet, "/books?page_size=99", "/books", "")
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = do(GetBook(m), http.MethodGet, "/books/b", "/books/:id", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"jobs":[{"id":"j"`)
	w = do(GetBook(m), http.MethodGet, "/books/missing", "/books/:id", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestCreateBookHandler(t *testing.T) {
	m := &mockBookService{}
	body := `{"company":"Novapay","title":"Sujets PFE 2027","year":2027,"published_on":"2026-11-18","pdf_url":"https://cdn.example/n.pdf","pages":24}`
	w := do(CreateBook(m), http.MethodPost, "/internal/books", "/internal/books", body)
	assert.Equal(t, http.StatusCreated, w.Code)
	assert.Equal(t, "Novapay", m.created.Company)

	for _, b := range []string{
		`{}`,
		`{"company":"N","title":"T","year":2019,"published_on":"2026-11-18"}`,
		`{"company":"N","title":"T","year":2027,"published_on":"18/11/2026"}`,
		`{"company":"N","title":"T","year":2027,"published_on":"2026-11-18","pdf_url":"http://x.io/a.pdf"}`,
		`{"company":"N","title":"T","year":2027,"published_on":"2026-11-18","pages":0}`,
	} {
		w := do(CreateBook(&mockBookService{}), http.MethodPost, "/internal/books", "/internal/books", b)
		assert.Equal(t, http.StatusBadRequest, w.Code, b)
	}
}
