// Package feeds reads the offers a company publishes on its careers page: the public feed of its applicant
// tracking system (Lever, Greenhouse, Recruitee, Workable, SmartRecruiters) when it has one, otherwise the page
// and the schema.org JobPosting data it publishes for search engines. Pages are read only where robots.txt allows.
package feeds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Kinds of source.
const (
	Lever           = "lever"
	LeverEU         = "lever_eu"
	Greenhouse      = "greenhouse"
	Recruitee       = "recruitee"
	Workable        = "workable"
	SmartRecruiters = "smartrecruiters"
	Page            = "page"
)

// Kinds lists every kind a source can have.
var Kinds = []string{Lever, LeverEU, Greenhouse, Recruitee, Workable, SmartRecruiters, Page}

// Posting is one offer as the source publishes it. Text is plain text (HTML removed).
type Posting struct {
	Title    string
	Company  string
	Location string
	URL      string
	Text     string
	PostedAt *time.Time
	Remote   bool
	// Contract is the job type a board gives (« Stage », "internship"...); Source names where an aggregator found the
	// offer (kept as the offer's source). Both are empty for careers pages.
	Contract string
	Source   string
}

// ErrBlocked is returned when robots.txt does not allow reading a page.
var ErrBlocked = errors.New("robots.txt does not allow this page")

// ErrBadURL is returned for a careers URL that is not an http(s) address.
var ErrBadURL = errors.New("careers URL must be an http(s) address")

// ErrAuth matches a response refusing the key or the access (401, 402, 403); ErrRateLimited matches a 429.
var (
	ErrAuth = errors.New("access refused")
	// ErrNoKey is a keyed board with no key at this moment: a plain error for the breaker, never a refused key.
	ErrNoKey       = errors.New("no API key")
	ErrRateLimited = errors.New("rate limit reached")
)

// StatusError is a response other than 200 OK. errors.Is matches ErrAuth and ErrRateLimited by its code.
type StatusError struct {
	Host string
	Code int
}

func (e *StatusError) Error() string { return fmt.Sprintf("fetch %s: status %d", e.Host, e.Code) }

func (e *StatusError) Is(target error) bool {
	switch target {
	case ErrAuth:
		return e.Code == http.StatusUnauthorized || e.Code == http.StatusPaymentRequired || e.Code == http.StatusForbidden
	case ErrRateLimited:
		return e.Code == http.StatusTooManyRequests
	}
	return false
}

// Detect tells how to read a careers URL: the tracking system and the board name in it, or Page.
func Detect(raw string) (kind, board string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return Page, ""
	}
	host := strings.ToLower(u.Host)
	first := strings.Split(strings.Trim(u.Path, "/"), "/")[0]
	switch {
	case host == "jobs.lever.co" && first != "":
		return Lever, first
	case host == "jobs.eu.lever.co" && first != "":
		return LeverEU, first
	case (host == "boards.greenhouse.io" || host == "job-boards.greenhouse.io") && first != "":
		return Greenhouse, first
	case strings.HasSuffix(host, ".recruitee.com") && host != "www.recruitee.com":
		return Recruitee, strings.TrimSuffix(host, ".recruitee.com")
	case host == "apply.workable.com" && first != "":
		return Workable, first
	case (host == "careers.smartrecruiters.com" || host == "jobs.smartrecruiters.com" || host == "smartrecruiters.com" || host == "www.smartrecruiters.com") && first != "":
		return SmartRecruiters, first
	}
	return Page, ""
}

// Reader fetches postings. Bases are the public API hosts (tests point them to a local server).
type Reader struct {
	HTTP      *http.Client
	UserAgent string
	// MaxPages bounds how many offer pages a Page source reads in one run; Delay spaces requests to one site.
	MaxPages int
	Delay    time.Duration
	// MaxBytes bounds one response body.
	MaxBytes int64

	LeverBase, LeverEUBase, GreenhouseBase, WorkableBase, SmartRecruitersBase string
	// RecruiteeBase is a format string taking the board name.
	RecruiteeBase string
	// Keyed aggregators.
	AdzunaBase, JSearchBase, TheirStackBase, CareerjetBase string

	robots *robotsCache
}

// NewReader returns a Reader for the real services.
func NewReader(userAgent string) *Reader {
	return &Reader{
		HTTP:                &http.Client{Timeout: 30 * time.Second},
		UserAgent:           userAgent,
		MaxPages:            40,
		Delay:               time.Second,
		MaxBytes:            4 << 20,
		LeverBase:           "https://api.lever.co",
		LeverEUBase:         "https://api.eu.lever.co",
		GreenhouseBase:      "https://boards-api.greenhouse.io",
		WorkableBase:        "https://apply.workable.com",
		SmartRecruitersBase: "https://api.smartrecruiters.com",
		RecruiteeBase:       "https://%s.recruitee.com",
		AdzunaBase:          "https://api.adzuna.com",
		JSearchBase:         "https://jsearch.p.rapidapi.com",
		TheirStackBase:      "https://api.theirstack.com",
		CareerjetBase:       "https://search.api.careerjet.net",
	}
}

// Read returns the postings of one source located in one of places (case-insensitive; empty keeps all).
// A posting with no location is kept: the review queue decides.
func (r *Reader) Read(ctx context.Context, kind, board, careersURL string, places []string) ([]Posting, error) {
	keep := InPlaces(places)
	var all []Posting
	var err error
	switch kind {
	case Lever:
		all, err = r.lever(ctx, r.LeverBase, board)
	case LeverEU:
		all, err = r.lever(ctx, r.LeverEUBase, board)
	case Greenhouse:
		all, err = r.greenhouse(ctx, board)
	case Recruitee:
		all, err = r.recruitee(ctx, board)
	case Workable:
		all, err = r.workable(ctx, board)
	case SmartRecruiters:
		all, err = r.smartRecruiters(ctx, board, keep)
	case Page:
		all, err = r.page(ctx, careersURL)
	default:
		return nil, fmt.Errorf("unknown source kind %q", kind)
	}
	if err != nil {
		return nil, err
	}
	out := make([]Posting, 0, len(all))
	for _, p := range all {
		if strings.TrimSpace(p.Title) != "" && keep(p.Location) {
			out = append(out, p)
		}
	}
	return out, nil
}

// InPlaces keeps a location that contains one of places (case-insensitive), or an empty location.
func InPlaces(places []string) func(string) bool {
	return func(location string) bool {
		loc := strings.ToLower(strings.TrimSpace(location))
		if len(places) == 0 || loc == "" {
			return true
		}
		for _, p := range places {
			if p = strings.ToLower(strings.TrimSpace(p)); p != "" && strings.Contains(loc, p) {
				return true
			}
		}
		return false
	}
}

var boardRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)

func checkBoard(board string) error {
	if !boardRe.MatchString(board) {
		return errors.New("invalid board name")
	}
	return nil
}

// get fetches a URL and returns its body, bounded by MaxBytes.
func (r *Reader) get(ctx context.Context, raw string) ([]byte, error) {
	return r.send(ctx, http.MethodGet, raw, nil, nil)
}

// Fetch gets a URL (an image or a page, without robots.txt: core/logos reads logos and icons) and returns its body,
// bounded by MaxBytes, and the URL it ended at after redirects.
func (r *Reader) Fetch(ctx context.Context, raw string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil || (req.URL.Scheme != "https" && req.URL.Scheme != "http") {
		return nil, "", ErrBadURL
	}
	req.Header.Set("User-Agent", r.UserAgent)
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("fetch %s: %w", hostOf(raw), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, "", &StatusError{Host: hostOf(raw), Code: resp.StatusCode}
	}
	limit := r.MaxBytes
	if limit <= 0 {
		limit = 4 << 20
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, "", fmt.Errorf("fetch %s: %w", hostOf(raw), err)
	}
	return body, resp.Request.URL.String(), nil
}

// send makes a request with extra headers (API keys) and an optional JSON body, and returns the response body,
// bounded by MaxBytes. Errors name the host only: a URL can carry a key.
func (r *Reader) send(ctx context.Context, method, raw string, header http.Header, body []byte) ([]byte, error) {
	var in io.Reader
	if body != nil {
		in = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, raw, in)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: bad request", hostOf(raw))
	}
	req.Header.Set("User-Agent", r.UserAgent)
	req.Header.Set("Accept-Language", "fr,en;q=0.8")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header[http.CanonicalHeaderKey(k)] = v
	}
	resp, err := r.HTTP.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("fetch %s: %w", hostOf(raw), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return nil, &StatusError{Host: hostOf(raw), Code: resp.StatusCode}
	}
	limit := r.MaxBytes
	if limit <= 0 {
		limit = 4 << 20
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func (r *Reader) getJSON(ctx context.Context, raw string, out any) error {
	return r.sendJSON(ctx, http.MethodGet, raw, nil, nil, out)
}

// sendJSON makes a request (in, when not nil, is sent as JSON) and decodes the JSON response into out.
func (r *Reader) sendJSON(ctx context.Context, method, raw string, header http.Header, in, out any) error {
	var payload []byte
	if in != nil {
		var err error
		if payload, err = json.Marshal(in); err != nil {
			return err
		}
	}
	body, err := r.send(ctx, method, raw, header, payload)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("read %s: unexpected response", hostOf(raw))
	}
	return nil
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return "source"
}

// wait pauses between two requests to the same site, or returns when the run is cancelled.
func (r *Reader) wait(ctx context.Context) error {
	if r.Delay <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(r.Delay)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func unixMillis(ms int64) *time.Time {
	if ms <= 0 {
		return nil
	}
	t := time.UnixMilli(ms).UTC()
	return &t
}

func parseTime(s string) *time.Time {
	s = strings.TrimSpace(s)
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05.000Z", "2006-01-02T15:04:05", "2006-01-02 15:04:05 MST", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			t = t.UTC()
			return &t
		}
	}
	return nil
}
