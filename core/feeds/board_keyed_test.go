package feeds

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// keyedServer serves a testdata fixture to every aggregator base and hands each request to check.
func keyedServer(t *testing.T, fixture string, check func(*http.Request)) *Reader {
	body, err := os.ReadFile(filepath.Join("testdata", fixture))
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		check(r)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	r := NewReader("9itchibot/1.0 (+test)")
	r.AdzunaBase, r.JSearchBase, r.TheirStackBase, r.CareerjetBase = srv.URL, srv.URL, srv.URL, srv.URL
	return r
}

func day(s string) *time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return &t
}

func TestAdzuna(t *testing.T) {
	var got *http.Request
	r := keyedServer(t, "adzuna.json", func(req *http.Request) { got = req })
	cfg := BoardConfig{Key: "secret-key", ID: "app-1", Queries: []string{"stage", "PFE"}, Countries: []string{"tn", "FR", "gb"}}
	b := newAdzuna(cfg, r)
	require.NotNil(t, b)

	res, err := b.Fetch(context.Background(), 1)
	require.NoError(t, err)
	assert.Equal(t, "/v1/api/jobs/gb/search/1", got.URL.Path, "no Tunisia on Adzuna: fr, gb only")
	q := got.URL.Query()
	assert.Equal(t, []string{"app-1", "secret-key", "stage", "50", "30"},
		[]string{q.Get("app_id"), q.Get("app_key"), q.Get("what"), q.Get("results_per_page"), q.Get("max_days_old")})
	assert.Equal(t, 2, res.Next)
	assert.Equal(t, 1, res.Calls)
	require.Len(t, res.Postings, 2)
	assert.Equal(t, Posting{Title: "Stage PFE Développeur Go", Company: "Acme SAS", Location: "Paris, Ile-de-France",
		URL: "https://www.adzuna.fr/land/ad/4412345678", Text: "Stage de fin d'études au sein de l'équipe plateforme…",
		PostedAt: day("2026-11-20T09:12:00Z"), Contract: "contract, full_time", Source: "Adzuna"}, res.Postings[0])

	res, err = b.Fetch(context.Background(), 7)
	require.NoError(t, err)
	assert.Equal(t, "PFE", got.URL.Query().Get("what"))
	assert.Equal(t, 0, res.Next, "last pair wraps to 0")

	assert.Nil(t, newAdzuna(BoardConfig{ID: "app-1", Queries: cfg.Queries, Countries: cfg.Countries}, r), "no key")
	assert.Nil(t, newAdzuna(BoardConfig{Key: "k", Queries: cfg.Queries, Countries: cfg.Countries}, r), "no app id")
	assert.Nil(t, newAdzuna(BoardConfig{Key: "k", ID: "app-1", Queries: cfg.Queries, Countries: []string{"tn"}}, r), "no country served")
}

func TestJSearch(t *testing.T) {
	var got *http.Request
	r := keyedServer(t, "jsearch.json", func(req *http.Request) { got = req })
	b := newJSearch(BoardConfig{Key: "ninja-key", Queries: []string{"stage"}, Countries: []string{"tn", "fr"}}, r)
	require.NotNil(t, b)

	res, err := b.Fetch(context.Background(), 1)
	require.NoError(t, err)
	assert.Equal(t, "/jsearch/search-v2", got.URL.Path)
	assert.Equal(t, "ninja-key", got.Header.Get("X-API-Key"))
	q := got.URL.Query()
	assert.Equal(t, []string{"stage", "fr", "fr", "month"}, []string{q.Get("query"), q.Get("country"), q.Get("language"), q.Get("date_posted")})
	assert.Equal(t, BoardResult{Next: 0, Calls: 1, Key: "ninja-key", Postings: []Posting{
		{Title: "Stage - Ingénieur DevOps", Company: "Gamma", Location: "Paris, France", URL: "https://www.linkedin.com/jobs/view/123",
			Text: "Vous rejoindrez l'équipe infrastructure.\nKubernetes, Terraform.", PostedAt: day("2026-11-20T00:00:00Z"),
			Contract: "Intern", Source: "LinkedIn"},
		{Title: "Internship Backend", Company: "Delta", Location: "Lyon, FR", URL: "https://delta.example/jobs/1",
			Text: "Go, PostgreSQL.", PostedAt: day("2026-11-19T08:30:00Z"), Remote: true, Contract: "Intern", Source: "JSearch"},
		{Title: "Stage PFE Data", Company: "Attijari Bank", Location: "Tunis", URL: "https://www.keejob.com/offres-emploi/1",
			Text: "Python, SQL.", PostedAt: day("2025-11-20T00:00:00Z"), Contract: "Stage", Source: "Keejob"},
	}}, res)

	assert.Nil(t, newJSearch(BoardConfig{Queries: []string{"stage"}, Countries: []string{"fr"}}, r), "no key")
}

func TestTheirStack(t *testing.T) {
	var got *http.Request
	var body map[string]any
	r := keyedServer(t, "theirstack.json", func(req *http.Request) {
		got = req
		assert.NoError(t, json.NewDecoder(req.Body).Decode(&body))
	})
	b := newTheirStack(BoardConfig{Key: "ts-key", Queries: []string{"stage", "PFE"}, Countries: []string{"tn"}}, r)
	require.NotNil(t, b)

	res, err := b.Fetch(context.Background(), 1)
	require.NoError(t, err)
	assert.Equal(t, http.MethodPost, got.Method)
	assert.Equal(t, "/v1/jobs/search", got.URL.Path)
	assert.Equal(t, "Bearer ts-key", got.Header.Get("Authorization"))
	assert.Equal(t, "application/json", got.Header.Get("Content-Type"))
	assert.Equal(t, []any{"PFE"}, body["job_title_or"])
	assert.Equal(t, []any{"TN"}, body["job_country_code_or"])
	assert.Equal(t, float64(30), body["posted_at_max_age_days"])
	assert.Equal(t, float64(theirStackLimit), body["limit"])
	assert.Equal(t, 0, res.Next)
	assert.Equal(t, 2, res.Calls, "one credit per job returned")
	require.Len(t, res.Postings, 2)
	assert.Equal(t, Posting{Title: "Stagiaire PFE Data Engineer", Company: "Epsilon", Location: "Tunis, Tunisia",
		URL: "https://jobs.lever.co/epsilon/1", Text: Text("## Mission\n\nPipeline **Spark** pour le PFE."),
		PostedAt: day("2026-11-21T00:00:00Z"), Contract: "internship, full_time", Source: "TheirStack"}, res.Postings[0])
	assert.Equal(t, "Sfax", res.Postings[1].Location)
	assert.Equal(t, "https://zeta.example/careers/2", res.Postings[1].URL)
	assert.True(t, res.Postings[1].Remote)

	assert.Nil(t, newTheirStack(BoardConfig{Queries: []string{"stage"}, Countries: []string{"tn"}}, r), "no key")
}

func TestCareerjet(t *testing.T) {
	var got *http.Request
	r := keyedServer(t, "careerjet.json", func(req *http.Request) { got = req })
	b := newCareerjet(BoardConfig{ID: "cj-key", Queries: []string{"stage"}, Countries: []string{"tn", "xx"}}, r)
	require.NotNil(t, b)

	res, err := b.Fetch(context.Background(), 0)
	require.NoError(t, err)
	assert.Equal(t, "/v4/query", got.URL.Path)
	assert.Equal(t, "Basic "+base64.StdEncoding.EncodeToString([]byte("cj-key:")), got.Header.Get("Authorization"))
	q := got.URL.Query()
	assert.Equal(t, []string{"stage", "fr_TN", "50", "9itchibot/1.0 (+test)"},
		[]string{q.Get("keywords"), q.Get("locale_code"), q.Get("page_size"), q.Get("user_agent")})
	assert.NotEmpty(t, q.Get("user_ip"))
	assert.Equal(t, "https://9itchi-pfe.com/jobs?q="+url.QueryEscape(q.Get("keywords")), got.Header.Get("Referer"))
	assert.Equal(t, 0, res.Next, "one pair: always 0")
	assert.Equal(t, 1, res.Calls)
	require.Len(t, res.Postings, 2)
	assert.Equal(t, Posting{Title: "Stage PFE Java", Company: "Eta", Location: "Tunis", URL: "https://jobviewtrack.com/fr-tn/job-1",
		Text: "Projet de fin d'études Java/Spring…", PostedAt: day("2026-11-15T19:13:43Z"), Source: "Careerjet"}, res.Postings[0])
	assert.Equal(t, day("2026-11-13T08:00:00Z"), res.Postings[1].PostedAt)

	assert.Nil(t, newCareerjet(BoardConfig{Queries: []string{"stage"}, Countries: []string{"tn"}}, r), "no key")
}

func TestKeyedBoardsRefusedKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	r := NewReader("test")
	r.AdzunaBase, r.JSearchBase, r.TheirStackBase, r.CareerjetBase = srv.URL, srv.URL, srv.URL, srv.URL
	cfg := BoardConfig{Key: "secret-key", ID: "app-1", Queries: []string{"stage"}, Countries: []string{"fr"}}
	for _, kind := range []string{Adzuna, JSearch, TheirStack, Careerjet} {
		b := Boards[kind](cfg, r)
		require.NotNil(t, b, kind)
		_, err := b.Fetch(context.Background(), 0)
		assert.True(t, errors.Is(err, ErrAuth), kind)
		assert.NotContains(t, err.Error(), "secret-key", kind)
	}
}
