package db

import "time"

// Job maps table jobs (the generated search column is never selected).
type Job struct {
	ID           string    `db:"id" json:"id"`
	Title        string    `db:"title" json:"title"`
	Company      string    `db:"company" json:"company"`
	Location     string    `db:"location" json:"location"`
	ContractType string    `db:"contract_type" json:"contract_type"`
	SourceURL    string    `db:"source_url" json:"source_url"`
	Source       string    `db:"source" json:"source"`
	Description  string    `db:"description" json:"description"`
	PostedAt     time.Time `db:"posted_at" json:"posted_at"`
	Hash         string    `db:"hash" json:"hash"`
	// PFE fields (nil = unknown).
	StipendTND     *int       `db:"stipend_tnd" json:"stipend_tnd"`
	DurationMonths *int       `db:"duration_months" json:"duration_months"`
	WorkMode       *string    `db:"work_mode" json:"work_mode"`
	StartsOn       *time.Time `db:"starts_on" json:"starts_on"`
	ClosesOn       *time.Time `db:"closes_on" json:"closes_on"`
	Skills         []string   `db:"skills" json:"skills"`
	PairOK         bool       `db:"pair_ok" json:"pair_ok"`
	BookID         *string    `db:"book_id" json:"book_id"`
	// Book fields of one topic (nil = not from a book, or unknown).
	Ref     *string `db:"ref" json:"ref"`
	PdfPage *int    `db:"pdf_page" json:"pdf_page"`
	Places  *int    `db:"places" json:"places"`
	Topic   *string `db:"topic" json:"topic"`
	// Review: students only see published offers; collected and imported ones start pending.
	ReviewStatus string     `db:"review_status" json:"review_status"`
	Origin       string     `db:"origin" json:"origin"`
	SourceID     *string    `db:"source_id" json:"source_id"`
	ReviewedAt   *time.Time `db:"reviewed_at" json:"reviewed_at"`
	// ReviewNote says why the automatic publishing left the offer pending; nil once published.
	ReviewNote *string `db:"review_note" json:"review_note,omitempty"`
	// ApplyEmail is where 1-click applications are sent; never exposed in public responses.
	ApplyEmail *string   `db:"apply_email" json:"-"`
	CreatedAt  time.Time `db:"created_at" json:"created_at"`
	UpdatedAt  time.Time `db:"updated_at" json:"updated_at"`
}

// JobSummary is a list row: a 300-char snippet instead of the full description.
type JobSummary struct {
	ID             string     `db:"id"`
	Title          string     `db:"title"`
	Company        string     `db:"company"`
	Location       string     `db:"location"`
	ContractType   string     `db:"contract_type"`
	SourceURL      string     `db:"source_url"`
	Source         string     `db:"source"`
	Snippet        string     `db:"snippet"`
	PostedAt       time.Time  `db:"posted_at"`
	StipendTND     *int       `db:"stipend_tnd"`
	DurationMonths *int       `db:"duration_months"`
	WorkMode       *string    `db:"work_mode"`
	StartsOn       *time.Time `db:"starts_on"`
	ClosesOn       *time.Time `db:"closes_on"`
	Skills         []string   `db:"skills"`
	PairOK         bool       `db:"pair_ok"`
	BookID         *string    `db:"book_id"`
	EasyApply      bool       `db:"easy_apply"`
	Ref            *string    `db:"ref"`
	PdfPage        *int       `db:"pdf_page"`
	Places         *int       `db:"places"`
	Topic          *string    `db:"topic"`
	ReviewStatus   string     `db:"review_status"`
	Origin         string     `db:"origin"`
	ReviewNote     *string    `db:"review_note"`
	CreatedAt      time.Time  `db:"created_at"`
	// Saved is true when JobFilter.UserID saved this offer.
	Saved bool `db:"saved"`
	// MatchScore is how well the student's skills fit the offer (0-100); nil when the student has no skills.
	MatchScore *int `db:"match_score"`
}

// Review states and origins of an offer.
const (
	ReviewPending   = "pending"
	ReviewPublished = "published"
	ReviewHidden    = "hidden"
	// ReviewArchived is a topic of an archived book: published again when the book is restored.
	ReviewArchived = "archived"
	// ReviewAny lists offers in every state but archived (admin: an archived topic went away with its book).
	ReviewAny = "any"

	OriginFeed = "feed"
	OriginSite = "site"
	OriginLink = "link"
	OriginBook = "book"
	// OriginBoard: read on a job board or aggregator.
	OriginBoard = "board"
)

// JobFilter holds validated search criteria for the repository.
type JobFilter struct {
	Query string
	// Contains keeps offers whose title or company contains it, case and accents aside (admin search).
	Contains     string
	Location     string
	ContractType string
	PostedAfter  *time.Time
	// Paid keeps offers with a stipend above 0; Flexible keeps hybrid and remote offers;
	// EasyApply keeps offers with an apply email; PairOK keeps offers open to pairs.
	Paid      bool
	Flexible  bool
	EasyApply bool
	PairOK    bool
	// Match filters come from a student's preferences: an offer passes when it says nothing about the point.
	Skills     []string   // offers sharing a skill, or listing none
	Places     []string   // location contains one of them
	AnyRemote  bool       // with Places: remote offers pass too
	WorkMode   string     // on_site|hybrid|remote
	WorkModes  []string   // any of these (student preferences)
	Duration   int        // months
	Durations  []int      // any of these (student preferences)
	StartMonth *time.Time // first day of the month the internship starts
	Topics     []string   // offers on one of these topics, or with no topic
	BookID     string     // offers of one PFE book
	ExcludeID  string     // leave this offer out (similar offers)
	// OpenOn hides offers whose closing date is before this day (nil = keep closed offers).
	OpenOn *time.Time
	// Review keeps offers in one review state; "" keeps published ones (what students see), ReviewAny keeps all but archived.
	Review string
	// ClosedBefore keeps offers whose closing date is before this day (admin « Date dépassée »).
	ClosedBefore *time.Time
	// VisibleSince keeps offers that students could see from this time on: reviewed since then, or added since then
	// when they needed no review (digest of new offers).
	VisibleSince *time.Time
	// SourceID and Origin keep the offers of one collected source, or of one origin (admin review queue).
	SourceID string
	Origin   string
	// UserID fills JobSummary.Saved; with SavedOnly, only the offers this user saved are kept.
	UserID    string
	SavedOnly bool
	// MatchSkills are the student's CV skills, lower-cased. With the skills of UserID's preferences they give
	// JobSummary.MatchScore, and Order "match" sorts by it.
	MatchSkills []string
	// Order is "" (newest first), "relevance" (needs Query), "closing" (closing soonest first), "match" or "book".
	Order  string
	Limit  int
	Offset int
}

// Sort orders of JobFilter.Order.
const (
	OrderRelevance = "relevance"
	OrderClosing   = "closing"
	OrderMatch     = "match"
	// OrderBook lists a book's topics as the PDF does.
	OrderBook = "book"
)

// JobIndexEntry is one published offer as the sitemap lists it.
type JobIndexEntry struct {
	ID        string
	UpdatedAt time.Time
}
