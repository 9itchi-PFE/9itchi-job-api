package db

import "time"

// Book maps table pfe_books: one document where a company publishes all its PFE topics.
type Book struct {
	ID          string    `db:"id"`
	Company     string    `db:"company"`
	Sector      *string   `db:"sector"`
	City        *string   `db:"city"`
	Title       string    `db:"title"`
	Summary     string    `db:"summary"`
	Year        int       `db:"year"`
	PublishedOn time.Time `db:"published_on"`
	PdfURL      *string   `db:"pdf_url"`
	Pages       *int      `db:"pages"`
	CreatedAt   time.Time `db:"created_at"`
	UpdatedAt   time.Time `db:"updated_at"`
}

// BookSummary is a list row: the book and how many of its topics are still open.
type BookSummary struct {
	Book
	OpenJobs int `db:"open_jobs"`
}
