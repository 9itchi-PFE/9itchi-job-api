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
	// Status says where an imported book stands; students only see published books. "" on a new book is published.
	Status string `db:"status"`
	// ImportError is a short code saying why the reading of the PDF failed or stopped early (BookErr*).
	ImportError string    `db:"import_error"`
	ImportedBy  *string   `db:"imported_by"`
	CreatedAt   time.Time `db:"created_at"`
	UpdatedAt   time.Time `db:"updated_at"`
}

// States of a book.
const (
	BookImporting = "importing" // its PDF is being read
	BookDraft     = "draft"     // read, waiting for the admin's check
	BookFailed    = "failed"    // the PDF could not be read into topics
	BookPublished = "published"
	BookArchived  = "archived" // taken away from students; its published topics are archived with it
)

// Why the reading of a PDF failed or stopped early.
const (
	BookErrAI       = "ai_unavailable" // ai-api could not read the pages
	BookErrNoTopics = "no_topics"      // no topic was found
	BookErrPartial  = "partial"        // the book is too long: only its first pages were read
	BookErrStorage  = "storage_error"  // the topics could not be stored
	BookErrKnown    = "already_known"  // every topic found is already an offer elsewhere (the same book imported twice)
)

// BookFile is the PDF of an imported book. Data is only read to serve or re-read the PDF.
type BookFile struct {
	BookID   string `db:"book_id"`
	Filename string `db:"filename"`
	Size     int    `db:"size"`
	Data     []byte `db:"data"`
}

// AdminBook is a row of the admin's list: the book, its file's name and how its topics stand.
type AdminBook struct {
	Book
	Filename  *string `db:"filename"`
	FileSize  *int    `db:"file_size"`
	Pending   int     `db:"pending"`
	Published int     `db:"published"`
	Hidden    int     `db:"hidden"`
	Archived  int     `db:"archived"`
}

// BookTopic is one topic of a book as the admin checks it.
type BookTopic struct {
	ID           string     `db:"id"`
	Ref          *string    `db:"ref"`
	Title        string     `db:"title"`
	Topic        *string    `db:"topic"`
	Skills       []string   `db:"skills"`
	PdfPage      *int       `db:"pdf_page"`
	ReviewStatus string     `db:"review_status"`
	ClosesOn     *time.Time `db:"closes_on"`
	// SubjectLen is the length of the description, in characters.
	SubjectLen     int        `db:"subject_len"`
	Location       string     `db:"location"`
	StartsOn       *time.Time `db:"starts_on"`
	DurationMonths *int       `db:"duration_months"`
	StipendTND     *int       `db:"stipend_tnd"`
	WorkMode       *string    `db:"work_mode"`
	ReviewNote     *string    `db:"review_note"`
}

// BookEdit is what « Informations communes » changes: the book itself, and Common on every topic not yet published.
type BookEdit struct {
	Company string
	Sector  *string
	City    *string
	Title   string
	Summary string
	Year    int
	Common  BookCommon
}

// BookCommon is applied to the topics of a book; a nil or empty field leaves the topics as they are.
type BookCommon struct {
	Location       string
	StartsOn       *time.Time
	ClosesOn       *time.Time
	DurationMonths *int
	StipendTND     *int
	WorkMode       string
}

// JobFill is what the automatic publishing adds to a pending offer where it has nothing; empty = nothing to add.
type JobFill struct {
	Location       string
	StartsOn       *time.Time
	DurationMonths *int
	WorkMode       string
	Skills         []string
}

// BookSummary is a list row: the book and how many of its topics are still open.
type BookSummary struct {
	Book
	OpenJobs int `db:"open_jobs"`
}
