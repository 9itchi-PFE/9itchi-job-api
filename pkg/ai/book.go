package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// bookTimeout is how long one run of pages may take: a model reads and writes far more than for one offer.
const bookTimeout = 3 * time.Minute

// BookPage is the text of one page of a PFE book.
type BookPage struct {
	Page int    `json:"page"`
	Text string `json:"text"`
}

// BookRequest is the body of POST /ai/books/extract: a run of pages of a book.
type BookRequest struct {
	Pages   []BookPage `json:"pages"`
	Company string     `json:"company,omitempty"`
	Today   string     `json:"today,omitempty"`
}

// BookTopic is one topic ai-api found; empty or nil means the pages do not say.
type BookTopic struct {
	Ref            string   `json:"ref"`
	Page           *int     `json:"page"`
	Places         *int     `json:"places"`
	Title          string   `json:"title"`
	Description    string   `json:"description"`
	Location       string   `json:"location"`
	StipendTND     *int     `json:"stipend_tnd"`
	DurationMonths *int     `json:"duration_months"`
	WorkMode       string   `json:"work_mode"`
	StartsOn       string   `json:"starts_on"`
	ClosesOn       string   `json:"closes_on"`
	Skills         []string `json:"skills"`
	Topic          string   `json:"topic"`
	PairOK         bool     `json:"pair_ok"`
	ApplyEmail     string   `json:"apply_email"`
}

// Book is what ai-api read on a run of pages: the book's own details and the topics that start there.
type Book struct {
	Company string      `json:"company"`
	Title   string      `json:"title"`
	Sector  string      `json:"sector"`
	City    string      `json:"city"`
	Summary string      `json:"summary"`
	Year    *int        `json:"year"`
	Topics  []BookTopic `json:"topics"`
}

// ExtractBook asks ai-api to read a run of pages of a PFE book. The pages are never logged.
func (c *Client) ExtractBook(ctx context.Context, req BookRequest) (*Book, error) {
	if c == nil || c.BaseURL == "" {
		return nil, ErrUnavailable
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, bookTimeout)
	defer cancel()
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/ai/books/extract", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("x-api-key", c.APIKey)
	// The client's own timeout is made for one offer; the context above bounds this call.
	hc := &http.Client{Transport: c.HTTP.Transport}
	resp, err := hc.Do(hr)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	switch {
	case resp.StatusCode == http.StatusBadRequest, resp.StatusCode == http.StatusRequestEntityTooLarge:
		return nil, fmt.Errorf("ai-api refused the pages")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	var out Book
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("%w: unreadable reply", ErrUnavailable)
	}
	return &out, nil
}
