package handlers

import (
	"bytes"
	"context"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"

	"github.com/gin-gonic/gin"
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

type mockBookAdmin struct {
	admin, id, filename, company string
	size                         int
	edit                         api.EditBookRequest
	publish                      api.PublishBookRequest
	forStudent                   bool
	listQuery                    api.AdminBookListQuery
}

func (m *mockBookAdmin) one(id string) (*api.AdminBookResponse, *models.ApiError) {
	m.id = id
	if id == "missing" {
		return nil, &models.ApiError{Code: http.StatusNotFound, Error: errors.New("book not found")}
	}
	return &api.AdminBookResponse{BookResponse: api.BookResponse{ID: "b"}, Status: "draft"}, nil
}
func (m *mockBookAdmin) AutoPublish(context.Context, string) (int, bool, error)     { return 0, false, nil }
func (m *mockBookAdmin) RetryAuto(context.Context, string, func()) *models.ApiError { return nil }
func (m *mockBookAdmin) Health(context.Context) (*api.BooksHealthResponse, *models.ApiError) {
	return &api.BooksHealthResponse{FailedLast24h: 1}, nil
}
func (m *mockBookAdmin) List(_ context.Context, q api.AdminBookListQuery) (*api.AdminBookListResponse, *models.ApiError) {
	m.listQuery = q
	return &api.AdminBookListResponse{Items: []api.AdminBookResponse{{Status: "importing"}}}, nil
}
func (m *mockBookAdmin) Get(_ context.Context, id string) (*api.AdminBookResponse, *models.ApiError) {
	return m.one(id)
}
func (m *mockBookAdmin) Import(_ context.Context, adminID, filename string, data []byte, company string) (*api.AdminBookResponse, *models.ApiError) {
	m.admin, m.filename, m.size, m.company = adminID, filename, len(data), company
	return m.one("b")
}
func (m *mockBookAdmin) Retry(_ context.Context, id string) (*api.AdminBookResponse, *models.ApiError) {
	return m.one(id)
}
func (m *mockBookAdmin) Edit(_ context.Context, id string, r api.EditBookRequest) (*api.AdminBookResponse, *models.ApiError) {
	m.edit = r
	return m.one(id)
}
func (m *mockBookAdmin) Publish(_ context.Context, adminID, id string, r api.PublishBookRequest) (*api.AdminBookResponse, *models.ApiError) {
	m.admin, m.publish = adminID, r
	return m.one(id)
}
func (m *mockBookAdmin) Delete(_ context.Context, id string) *models.ApiError {
	_, err := m.one(id)
	return err
}
func (m *mockBookAdmin) Archive(_ context.Context, id string) (*api.AdminBookResponse, *models.ApiError) {
	return m.one(id)
}
func (m *mockBookAdmin) Unarchive(_ context.Context, id string) (*api.AdminBookResponse, *models.ApiError) {
	return m.one(id)
}
func (m *mockBookAdmin) File(_ context.Context, id string, forStudent bool) (*db.BookFile, *models.ApiError) {
	m.forStudent = forStudent
	if _, err := m.one(id); err != nil {
		return nil, err
	}
	return &db.BookFile{Filename: "sujets été 2027.pdf", Data: []byte("%PDF-1.4 x")}, nil
}

func upload(h gin.HandlerFunc, field, filename string, data []byte, company string) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if field != "" {
		part, _ := mw.CreateFormFile(field, filename)
		_, _ = part.Write(data)
	}
	_ = mw.WriteField("company", company)
	_ = mw.Close()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/admin/books/import", asAdmin(h))
	req := httptest.NewRequest(http.MethodPost, "/admin/books/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestBookAdminHandlers(t *testing.T) {
	m := &mockBookAdmin{}
	w := upload(ImportBook(m), "file", "novapay.pdf", []byte("%PDF-1.4 abc"), "Novapay")
	assert.Equal(t, http.StatusAccepted, w.Code)
	assert.Equal(t, "admin-1", m.admin)
	assert.Equal(t, "novapay.pdf", m.filename)
	assert.Equal(t, 12, m.size)
	assert.Equal(t, "Novapay", m.company)
	assert.Contains(t, w.Body.String(), `"status":"draft"`)

	w = upload(ImportBook(m), "", "", nil, "Novapay")
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = upload(ImportBook(m), "file", "big.pdf", make([]byte, api.MaxBookPDF+(2<<20)), "")
	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	w = do(ImportBook(m), http.MethodPost, "/admin/books/import", "/admin/books/import", `{"file":"x"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code, "a JSON body is not an upload")

	w = do(ListAdminBooks(m), http.MethodGet, "/admin/books", "/admin/books", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"status":"importing"`)
	w = do(ListAdminBooks(m), http.MethodGet, "/admin/books?status=failed&page=2&page_size=10", "/admin/books", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, api.AdminBookListQuery{Status: "failed", Page: 2, PageSize: 10}, m.listQuery)
	for _, qs := range []string{"status=lost", "page=-1", "page=x", "page=1&page_size=101"} {
		assert.Equal(t, http.StatusBadRequest, do(ListAdminBooks(m), http.MethodGet, "/admin/books?"+qs, "/admin/books", "").Code, qs)
	}
	w = do(GetAdminBook(m), http.MethodGet, "/admin/books/b", "/admin/books/:id", "")
	assert.Equal(t, http.StatusOK, w.Code)
	w = do(GetAdminBook(m), http.MethodGet, "/admin/books/missing", "/admin/books/:id", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	w = do(RetryBook(m), http.MethodPost, "/admin/books/b/retry", "/admin/books/:id/retry", "")
	assert.Equal(t, http.StatusAccepted, w.Code)

	w = do(EditBook(m), http.MethodPatch, "/admin/books/b", "/admin/books/:id",
		`{"company":"Novapay","title":"PFE Book","year":2027,"topics":{"starts_on":"2027-02-03","stipend_tnd":800,"work_mode":"hybrid"}}`)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, 800, *m.edit.Topics.StipendTND)
	for _, body := range []string{`{}`, `{bad`, `{"company":"N","title":"T","year":1999}`, `{"company":"N","title":"T","year":2027,"topics":{"starts_on":"03/02/2027"}}`,
		`{"company":"N","title":"T","year":2027,"topics":{"work_mode":"moon"}}`, `{"company":"N","title":"T","year":2027,"topics":{"duration_months":13}}`} {
		assert.Equal(t, http.StatusBadRequest, do(EditBook(m), http.MethodPatch, "/admin/books/b", "/admin/books/:id", body).Code, body)
	}

	w = do(asAdmin(PublishBook(m)), http.MethodPost, "/admin/books/b/publish", "/admin/books/:id/publish", `{"job_ids":["aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"]}`)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "admin-1", m.admin)
	assert.Len(t, m.publish.JobIDs, 1)
	for _, body := range []string{`{}`, `{"job_ids":[]}`, `{"job_ids":["x"]}`} {
		assert.Equal(t, http.StatusBadRequest, do(PublishBook(m), http.MethodPost, "/admin/books/b/publish", "/admin/books/:id/publish", body).Code, body)
	}

	w = do(DeleteBook(m), http.MethodDelete, "/admin/books/b", "/admin/books/:id", "")
	assert.Equal(t, http.StatusNoContent, w.Code)
	w = do(DeleteBook(m), http.MethodDelete, "/admin/books/missing", "/admin/books/:id", "")
	assert.Equal(t, http.StatusNotFound, w.Code)

	for name, h := range map[string]gin.HandlerFunc{"archive": ArchiveBook(m), "unarchive": UnarchiveBook(m)} {
		w = do(h, http.MethodPost, "/admin/books/b/"+name, "/admin/books/:id/"+name, "")
		assert.Equal(t, http.StatusOK, w.Code, name)
		w = do(h, http.MethodPost, "/admin/books/missing/"+name, "/admin/books/:id/"+name, "")
		assert.Equal(t, http.StatusNotFound, w.Code, name)
	}

	w = do(BookPDF(m, true), http.MethodGet, "/books/b/pdf", "/books/:id/pdf", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.True(t, m.forStudent)
	assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"))
	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.Contains(t, w.Header().Get("Content-Disposition"), "inline")
	assert.Equal(t, "%PDF-1.4 x", w.Body.String())
	w = do(BookPDF(m, false), http.MethodGet, "/admin/books/missing/pdf", "/admin/books/:id/pdf", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.False(t, m.forStudent)
}

func TestBookPDFAnswersByteRangesAndItsETag(t *testing.T) {
	m := &mockBookAdmin{}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/books/:id/pdf", BookPDF(m, true))

	req := httptest.NewRequest(http.MethodGet, "/books/b/pdf", nil)
	req.Header.Set("Range", "bytes=0-3")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusPartialContent, w.Code, "a viewer reads only the bytes of the pages it shows")
	assert.Equal(t, "%PDF", w.Body.String())
	assert.Equal(t, "bytes 0-3/10", w.Header().Get("Content-Range"))
	assert.Equal(t, "application/pdf", w.Header().Get("Content-Type"))
	etag := w.Header().Get("ETag")
	assert.NotEmpty(t, etag)

	req = httptest.NewRequest(http.MethodGet, "/books/b/pdf", nil)
	req.Header.Set("If-None-Match", etag)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	assert.Equal(t, http.StatusNotModified, w.Code, "a PDF already read is not sent again")
}
