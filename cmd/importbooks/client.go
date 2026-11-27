package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"path/filepath"
	"strings"
	"time"

	"9itchi-job-api/models/api"
)

// errUnauthorized is a 401: the access token expired (15 min) or the account is not an admin.
var errUnauthorized = errors.New("unauthorized")

// apiClient talks to account-api (login, refresh) and job-api (books, logos) as an admin.
type apiClient struct {
	jobURL, accountURL string
	http               *http.Client
	access, refresh    string
}

func newAPIClient(jobURL, accountURL string) *apiClient {
	return &apiClient{jobURL: strings.TrimRight(jobURL, "/"), accountURL: strings.TrimRight(accountURL, "/"),
		http: &http.Client{Timeout: 2 * time.Minute}}
}

type tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	User         struct {
		Role string `json:"role"`
	} `json:"user"`
}

func (c *apiClient) login(email, password string) error {
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	var t tokens
	if err := c.do(http.MethodPost, c.accountURL+"/auth/login", "application/json", bytes.NewReader(body), false, &t); err != nil {
		if errors.Is(err, errUnauthorized) {
			return errors.New("connexion refusée : email ou mot de passe incorrect")
		}
		return fmt.Errorf("connexion : %w", err)
	}
	if t.User.Role != "" && t.User.Role != "admin" {
		return errors.New("ce compte n'est pas administrateur")
	}
	c.access, c.refresh = t.AccessToken, t.RefreshToken
	return nil
}

func (c *apiClient) refreshTokens() error {
	if c.refresh == "" {
		return errUnauthorized
	}
	body, _ := json.Marshal(map[string]string{"refresh_token": c.refresh})
	var t tokens
	if err := c.do(http.MethodPost, c.accountURL+"/auth/refresh", "application/json", bytes.NewReader(body), false, &t); err != nil {
		return err
	}
	c.access, c.refresh = t.AccessToken, t.RefreshToken
	return nil
}

// authed sends an admin request, refreshing the access token once when it has expired.
func (c *apiClient) authed(method, url string, body func() (io.Reader, string), out any) error {
	for attempt := 0; ; attempt++ {
		r, ctype := body()
		err := c.do(method, url, ctype, r, true, out)
		if errors.Is(err, errUnauthorized) && attempt == 0 {
			if rerr := c.refreshTokens(); rerr == nil {
				continue
			}
		}
		return err
	}
}

func (c *apiClient) do(method, url, ctype string, body io.Reader, auth bool, out any) error {
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if auth {
		req.Header.Set("Authorization", "Bearer "+c.access)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode == http.StatusUnauthorized {
		return errUnauthorized
	}
	if res.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = strings.TrimSpace(string(data))
			if len(e.Error) > 200 {
				e.Error = e.Error[:200]
			}
		}
		return &httpError{Status: res.StatusCode, Message: e.Error}
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

type httpError struct {
	Status  int
	Message string
}

func (e *httpError) Error() string { return fmt.Sprintf("HTTP %d : %s", e.Status, e.Message) }

func (c *apiClient) listBooks() ([]api.AdminBookResponse, error) {
	var out api.AdminBookListResponse
	err := c.authed(http.MethodGet, c.jobURL+"/admin/books", func() (io.Reader, string) { return nil, "" }, &out)
	return out.Items, err
}

func (c *apiClient) getBook(id string) (*api.AdminBookResponse, error) {
	var out api.AdminBookResponse
	err := c.authed(http.MethodGet, c.jobURL+"/admin/books/"+id, func() (io.Reader, string) { return nil, "" }, &out)
	return &out, err
}

func (c *apiClient) importBook(filename string, data []byte, company string) (*api.AdminBookResponse, error) {
	var out api.AdminBookResponse
	err := c.authed(http.MethodPost, c.jobURL+"/admin/books/import", func() (io.Reader, string) {
		return multipartBody(map[string]string{"company": company}, "file", filename, "application/pdf", data)
	}, &out)
	return &out, err
}

func (c *apiClient) listLogos() (map[string]bool, error) {
	var out api.LogoListResponse
	if err := c.do(http.MethodGet, c.jobURL+"/public/logos", "", nil, false, &out); err != nil {
		return nil, err
	}
	keys := map[string]bool{}
	for _, l := range out.Items {
		keys[l.Key] = true
	}
	return keys, nil
}

func (c *apiClient) uploadLogo(company, filename string, data []byte) error {
	ctype := "image/png"
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".jpg", ".jpeg":
		ctype = "image/jpeg"
	case ".webp":
		ctype = "image/webp"
	}
	return c.authed(http.MethodPut, c.jobURL+"/admin/logos", func() (io.Reader, string) {
		return multipartBody(map[string]string{"company": company}, "file", filepath.Base(filename), ctype, data)
	}, nil)
}

func multipartBody(fields map[string]string, field, filename, ctype string, data []byte) (io.Reader, string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		if v != "" {
			_ = w.WriteField(k, v)
		}
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, filename))
	h.Set("Content-Type", ctype)
	part, _ := w.CreatePart(h)
	_, _ = part.Write(data)
	_ = w.Close()
	return &buf, w.FormDataContentType()
}
