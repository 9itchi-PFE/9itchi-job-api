package ai

import (
	"context"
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
	var out Book
	if err := c.post(ctx, "/ai/books/extract", req, &out, bookTimeout, 4<<20, "pages"); err != nil {
		return nil, unavailableOnEnd(err)
	}
	return &out, nil
}
