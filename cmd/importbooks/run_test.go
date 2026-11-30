package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"9itchi-job-api/models/api"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeAPI is a bookAPI whose calls are func fields.
type fakeAPI struct {
	listBooksFn  func() ([]api.AdminBookResponse, error)
	getBookFn    func(id string) (*api.AdminBookResponse, error)
	importBookFn func(filename string, data []byte, company string) (*api.AdminBookResponse, error)
	listLogosFn  func() (map[string]bool, error)
	uploadLogoFn func(company, filename string, data []byte) error
}

func (f *fakeAPI) listBooks() ([]api.AdminBookResponse, error) { return f.listBooksFn() }
func (f *fakeAPI) getBook(id string) (*api.AdminBookResponse, error) {
	return f.getBookFn(id)
}
func (f *fakeAPI) importBook(fn string, d []byte, c string) (*api.AdminBookResponse, error) {
	return f.importBookFn(fn, d, c)
}
func (f *fakeAPI) listLogos() (map[string]bool, error)     { return f.listLogosFn() }
func (f *fakeAPI) uploadLogo(c, fn string, d []byte) error { return f.uploadLogoFn(c, fn, d) }

func setupFolder(t *testing.T) string {
	dir := t.TempDir()
	for _, n := range []string{"Acme.pdf", "Beta.pdf", "Old.pdf", "Skip.pdf"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, n), []byte("%PDF-1.4 "+n), 0o644))
	}
	require.NoError(t, os.MkdirAll(filepath.Join(dir, logoDir), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, logoDir, "Acme.png"), []byte("logo"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, logoDir, "Old.png"), []byte("logo"), 0o644))
	return dir
}

func TestImportAll(t *testing.T) {
	dir := setupFolder(t)
	rows := []planRow{
		{File: "Acme.pdf", Import: true, Company: "Acme", Logo: filepath.Join(logoDir, "Acme.png")},
		{File: "Beta.pdf", Import: true, Company: ""}, // the AI names the company
		{File: "Old.pdf", Import: true, Company: "Old", Logo: filepath.Join(logoDir, "Old.png")},
		{File: "Skip.pdf", Import: false},
	}
	oldName := "Old.pdf"
	var imported []string
	var uploaded []string
	polls := 0
	f := &fakeAPI{
		listBooksFn: func() ([]api.AdminBookResponse, error) {
			b := api.AdminBookResponse{Status: "draft", FileName: &oldName}
			b.ID, b.Company = "old-id", "Old Co"
			return []api.AdminBookResponse{b}, nil
		},
		listLogosFn: func() (map[string]bool, error) { return map[string]bool{"old co": true}, nil },
		importBookFn: func(fn string, d []byte, c string) (*api.AdminBookResponse, error) {
			imported = append(imported, fn+"|"+c)
			b := &api.AdminBookResponse{Status: "importing"}
			b.ID, b.Company = fn+"-id", c
			return b, nil
		},
		getBookFn: func(id string) (*api.AdminBookResponse, error) {
			polls++
			b := &api.AdminBookResponse{Status: "draft", Counts: api.BookTopicCounts{Pending: 7}}
			b.ID = id
			b.Company = map[string]string{"Acme.pdf-id": "Acme", "Beta.pdf-id": "Beta Systems"}[id]
			return b, nil
		},
		uploadLogoFn: func(c, fn string, d []byte) error { uploaded = append(uploaded, c); return nil },
	}
	var out bytes.Buffer
	res, err := importAll(dir, rows, f, runOptions{Wait: time.Minute}, &out, func(time.Duration) {})
	require.NoError(t, err)

	assert.Equal(t, []string{"Acme.pdf|Acme", "Beta.pdf|"}, imported)
	assert.Equal(t, []string{"Acme"}, uploaded) // Beta has no logo; Old already has one
	require.Len(t, res, 3)
	assert.Equal(t, "draft", res[0].Status)
	assert.Equal(t, "7", res[0].Topics)
	assert.Equal(t, "envoyé", res[0].Logo)
	assert.Equal(t, "Beta Systems", res[1].Company)
	assert.Equal(t, "aucun", res[1].Logo)
	assert.Equal(t, "déjà sur le site : même nom de fichier", res[2].Message)
	assert.Equal(t, "déjà présent", res[2].Logo)
	assert.Equal(t, 2, polls)
}

func TestImportAllRefusedAndLimit(t *testing.T) {
	dir := setupFolder(t)
	rows := []planRow{{File: "Acme.pdf", Import: true, Company: "Acme"}, {File: "Beta.pdf", Import: true, Company: "Beta"}}
	f := &fakeAPI{
		listBooksFn: func() ([]api.AdminBookResponse, error) { return nil, nil },
		listLogosFn: func() (map[string]bool, error) { return nil, errors.New("down") },
		importBookFn: func(string, []byte, string) (*api.AdminBookResponse, error) {
			return nil, &httpError{Status: 422, Message: "this PDF holds no text"}
		},
	}
	var out bytes.Buffer
	res, err := importAll(dir, rows, f, runOptions{Limit: 1}, &out, func(time.Duration) {})
	require.NoError(t, err)
	require.Len(t, res, 1)
	assert.Equal(t, "refusé", res[0].Status)
	assert.Contains(t, res[0].Message, "422")
	assert.Contains(t, out.String(), "attention")
}

func TestImportAllStopsOnUnauthorized(t *testing.T) {
	dir := setupFolder(t)
	f := &fakeAPI{
		listBooksFn:  func() ([]api.AdminBookResponse, error) { return nil, nil },
		listLogosFn:  func() (map[string]bool, error) { return map[string]bool{}, nil },
		importBookFn: func(string, []byte, string) (*api.AdminBookResponse, error) { return nil, errUnauthorized },
	}
	_, err := importAll(dir, []planRow{{File: "Acme.pdf", Import: true}, {File: "Beta.pdf", Import: true}}, f, runOptions{}, io.Discard, func(time.Duration) {})
	assert.ErrorContains(t, err, "arrêt")

	f.listBooksFn = func() ([]api.AdminBookResponse, error) { return nil, errors.New("down") }
	_, err = importAll(dir, nil, f, runOptions{}, io.Discard, func(time.Duration) {})
	assert.ErrorContains(t, err, "liste des books")
}

func TestWaitReadGivesUp(t *testing.T) {
	calls := 0
	f := &fakeAPI{getBookFn: func(id string) (*api.AdminBookResponse, error) {
		calls++
		return &api.AdminBookResponse{Status: "importing"}, nil
	}}
	b := waitRead(f, &api.AdminBookResponse{Status: "importing"}, 20*time.Second, func(time.Duration) {})
	assert.Equal(t, "importing", b.Status)
	assert.Equal(t, 4, calls)
}

// The HTTP client logs in, refreshes an expired token once, and sends the PDF as multipart.
func TestAPIClientRefreshAndImport(t *testing.T) {
	expired := true
	var gotCompany, gotFile string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/account/auth/login":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "a1", "refresh_token": "r1", "user": map[string]string{"role": "admin"}})
		case "/account/auth/refresh":
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "a2", "refresh_token": "r2"})
		case "/job/admin/books/import":
			if expired && r.Header.Get("Authorization") == "Bearer a1" {
				expired = false
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			require.NoError(t, r.ParseMultipartForm(1<<20))
			gotCompany = r.FormValue("company")
			fh := r.MultipartForm.File["file"][0]
			gotFile = fh.Filename
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "b1", "status": "importing", "company": "Acme"})
		default:
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "not found"})
		}
	}))
	defer srv.Close()

	c := newAPIClient(srv.URL+"/job", srv.URL+"/account")
	require.NoError(t, c.login("admin@example.com", "secret"))
	b, err := c.importBook("Acme.pdf", []byte("%PDF"), "Acme")
	require.NoError(t, err)
	assert.Equal(t, "b1", b.ID)
	assert.Equal(t, "Acme", gotCompany)
	assert.Equal(t, "Acme.pdf", gotFile)
	assert.Equal(t, "a2", c.access)

	_, err = c.getBook("missing")
	var he *httpError
	require.ErrorAs(t, err, &he)
	assert.Equal(t, 404, he.Status)
	assert.Equal(t, "not found", he.Message)
}

func TestAPIClientLoginRefusesNonAdmin(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "a", "user": map[string]string{"role": "candidate"}})
	}))
	defer srv.Close()
	assert.ErrorContains(t, newAPIClient(srv.URL, srv.URL).login("x@example.com", "p"), "administrateur")

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer bad.Close()
	assert.ErrorContains(t, newAPIClient(bad.URL, bad.URL).login("x@example.com", "p"), "incorrect")
}
