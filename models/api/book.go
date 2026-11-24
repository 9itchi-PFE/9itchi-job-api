package api

import "time"

// BookBrief is the PFE book an offer belongs to (« Fait partie du Novapay Systems PFE book · 11 autres sujets »).
type BookBrief struct {
	ID       string  `json:"id"`
	Company  string  `json:"company"`
	Sector   *string `json:"sector"`
	Title    string  `json:"title"`
	Year     int     `json:"year"`
	OpenJobs int     `json:"open_jobs"`
}

// BookResponse is a PFE book. In a list, OpenJobs and ForYou count its open topics; GET /books/:id adds its topics.
type BookResponse struct {
	ID          string    `json:"id"`
	Company     string    `json:"company"`
	Sector      *string   `json:"sector"`
	City        *string   `json:"city"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary"`
	Year        int       `json:"year"`
	PublishedOn string    `json:"published_on"`
	PdfURL      *string   `json:"pdf_url"`
	Pages       *int      `json:"pages"`
	OpenJobs    int       `json:"open_jobs"`
	ForYou      int       `json:"for_you"`
	CreatedAt   time.Time `json:"created_at"`
	// Jobs are all the topics of the book, closed ones included (GET /books/:id only).
	Jobs []JobSummaryResponse `json:"jobs,omitempty"`
}

// BookListQuery is the query string of GET /books.
type BookListQuery struct {
	Page     int `form:"page" binding:"omitempty,min=1"`
	PageSize int `form:"page_size" binding:"omitempty,min=1,max=50"`
}

// BookListResponse is a page of GET /books.
type BookListResponse struct {
	Items    []BookResponse `json:"items"`
	Total    int            `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}

// CreateBookRequest is the body of POST /internal/books. Its topics are then pushed to /internal/jobs/ingest with book_id.
type CreateBookRequest struct {
	Company     string  `json:"company" binding:"required,max=200"`
	Sector      *string `json:"sector" binding:"omitempty,max=80"`
	City        *string `json:"city" binding:"omitempty,max=80"`
	Title       string  `json:"title" binding:"required,max=200"`
	Summary     string  `json:"summary" binding:"max=1000"`
	Year        int     `json:"year" binding:"required,min=2020,max=2100"`
	PublishedOn string  `json:"published_on" binding:"required,datetime=2006-01-02"`
	PdfURL      *string `json:"pdf_url" binding:"omitempty,max=2000,url,startswith=https://"`
	Pages       *int    `json:"pages" binding:"omitempty,min=1,max=500"`
}
