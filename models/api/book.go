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
	// HasPDF says the PDF is kept by 9itchi and served by GET /books/:id/pdf (GET /books/:id only).
	HasPDF bool `json:"has_pdf"`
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

// MaxBookPDF is the largest PDF an admin can import (20 MB).
const MaxBookPDF = 20 << 20

// BookTopicCounts says how the topics of a book stand.
type BookTopicCounts struct {
	Pending   int `json:"pending"`
	Published int `json:"published"`
	Hidden    int `json:"hidden"`
	Archived  int `json:"archived"`
}

// BookTopicResponse is one topic of a book on the admin's check screen. Ready is false when the subject is too
// short or names no skill: it is « à vérifier ».
type BookTopicResponse struct {
	ID           string   `json:"id"`
	Ref          *string  `json:"ref"`
	Title        string   `json:"title"`
	Topic        *string  `json:"topic"`
	Skills       []string `json:"skills"`
	PdfPage      *int     `json:"pdf_page"`
	ReviewStatus string   `json:"review_status"`
	Ready        bool     `json:"ready"`
	// ReviewNote says why the automatic publishing left the topic pending.
	ReviewNote *string `json:"review_note,omitempty"`
}

// BookCommon is what « Informations communes » applies to every topic of a book that is not published yet. In a
// response a field is filled when all those topics agree on it; in a request an empty field leaves them as they are.
type BookCommon struct {
	Location       string `json:"location" binding:"max=200"`
	StartsOn       string `json:"starts_on" binding:"omitempty,datetime=2006-01-02"`
	ClosesOn       string `json:"closes_on" binding:"omitempty,datetime=2006-01-02"`
	DurationMonths *int   `json:"duration_months" binding:"omitempty,min=1,max=12"`
	StipendTND     *int   `json:"stipend_tnd" binding:"omitempty,min=0,max=100000"`
	WorkMode       string `json:"work_mode" binding:"omitempty,oneof=on_site hybrid remote"`
}

// AdminBookResponse is a book as the team sees it: in any state, with its file and how its topics stand.
// Status is importing (the PDF is being read), draft (to check), failed (ImportError says why) or published.
type AdminBookResponse struct {
	BookResponse
	Status      string          `json:"status"`
	ImportError string          `json:"import_error"`
	FileName    *string         `json:"file_name"`
	FileSize    *int            `json:"file_size"`
	Counts      BookTopicCounts `json:"counts"`
	// Topics and Common come with GET /admin/books/:id only.
	Topics []BookTopicResponse `json:"topics,omitempty"`
	Common *BookCommon         `json:"common,omitempty"`
}

// AdminBookListResponse wraps GET /admin/books, newest first.
type AdminBookListResponse struct {
	Items []AdminBookResponse `json:"items"`
	// Total is how many books match the status asked; Counts how many books each status has, all of them.
	Total    int            `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
	Counts   map[string]int `json:"counts"`
}

// AdminBookListQuery is the query string of GET /admin/books. Without page, every book comes back on one page
// (importbooks reads them all); with it, page_size books (20 by default).
type AdminBookListQuery struct {
	Status string `form:"status" binding:"omitempty,oneof=importing draft failed published archived"`
	// Q keeps books whose company, title or file name contains it (case and accents aside); counts stay global.
	Q        string `form:"q" binding:"max=100"`
	Page     int    `form:"page" binding:"omitempty,min=1"`
	PageSize int    `form:"page_size" binding:"omitempty,min=1,max=100"`
}

// EditBookRequest is the body of PATCH /admin/books/:id: the book, and what to apply to its unpublished topics.
type EditBookRequest struct {
	Company string      `json:"company" binding:"required,max=200"`
	Sector  *string     `json:"sector" binding:"omitempty,max=80"`
	City    *string     `json:"city" binding:"omitempty,max=80"`
	Title   string      `json:"title" binding:"required,max=200"`
	Summary string      `json:"summary" binding:"max=1000"`
	Year    int         `json:"year" binding:"required,min=2020,max=2100"`
	Topics  *BookCommon `json:"topics"`
}

// PublishBookRequest names the topics of the book to show to students with it.
type PublishBookRequest struct {
	JobIDs []string `json:"job_ids" binding:"required,min=1,max=100,dive,uuid"`
}

// BooksHealthResponse is GET /internal/health/books, read by the watch: the books whose reading failed in the last
// 24 hours, and those still being read long after they should have ended.
type BooksHealthResponse struct {
	FailedLast24h int `json:"failed_last_24h"`
	Stuck         int `json:"stuck"`
}

// AutoPublishStarted answers POST /admin/books/auto-publish and /internal/books/auto-publish: false when a run is
// already going on.
type AutoPublishStarted struct {
	Started bool `json:"started"`
}

// AutoPublishProgress is GET /admin/books/auto-publish: the current or last backlog run of this instance.
type AutoPublishProgress struct {
	Running         bool       `json:"running"`
	StartedAt       *time.Time `json:"started_at"`
	FinishedAt      *time.Time `json:"finished_at"`
	BooksPublished  int        `json:"books_published"`
	TopicsPublished int        `json:"topics_published"`
	// TopicsLeft is the book topics still pending when the run ended.
	TopicsLeft      int `json:"topics_left"`
	OffersPublished int `json:"offers_published"`
	// Retried is the failed books read again.
	Retried int `json:"retried"`
	Errors  int `json:"errors"`
}
