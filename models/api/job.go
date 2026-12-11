package api

import "time"

// ListJobsQuery is the query string of GET /jobs.
type ListJobsQuery struct {
	Q             string `form:"q" binding:"omitempty,max=200"`
	Location      string `form:"location" binding:"omitempty,max=200"`
	ContractType  string `form:"contract_type" binding:"omitempty,oneof=full_time part_time contract internship freelance other"`
	PostedAfter   string `form:"posted_after" binding:"omitempty,datetime=2006-01-02"`
	Paid          bool   `form:"paid"`
	Flexible      bool   `form:"flexible"`
	EasyApply     bool   `form:"easy_apply"`
	PairOK        bool   `form:"pair_ok"`
	IncludeClosed bool   `form:"include_closed"`
	// Tab is the offers screen tab: for_you (the student's preferences), all (default) or saved.
	Tab string `form:"tab" binding:"omitempty,oneof=for_you all saved"`
	// More filters (« Plus de filtres »): topic, duration, start month, work mode, and the offers of one PFE book.
	Topic          string `form:"topic" binding:"omitempty,oneof=embedded web mobile data cloud security networks"`
	DurationMonths int    `form:"duration_months" binding:"omitempty,min=1,max=12"`
	StartMonth     string `form:"start_month" binding:"omitempty,datetime=2006-01"`
	WorkMode       string `form:"work_mode" binding:"omitempty,oneof=on_site hybrid remote"`
	BookID         string `form:"book_id" binding:"omitempty,uuid"`
	// Skill lists the student's CV skills (repeat the parameter); sort=match puts first the offers they cover best.
	Skill    []string `form:"skill" binding:"max=50,dive,max=50"`
	Sort     string   `form:"sort" binding:"omitempty,oneof=date relevance closing match"`
	Page     int      `form:"page" binding:"omitempty,min=1"`
	PageSize int      `form:"page_size" binding:"omitempty,min=1,max=100"`
}

// JobSummaryResponse is a list item (snippet only, no full description).
type JobSummaryResponse struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	Company        string    `json:"company"`
	Location       string    `json:"location"`
	ContractType   string    `json:"contract_type"`
	SourceURL      string    `json:"source_url"`
	Source         string    `json:"source"`
	Snippet        string    `json:"snippet"`
	PostedAt       time.Time `json:"posted_at"`
	StipendTND     *int      `json:"stipend_tnd"`
	DurationMonths *int      `json:"duration_months"`
	WorkMode       *string   `json:"work_mode"`
	StartsOn       *string   `json:"starts_on"`
	ClosesOn       *string   `json:"closes_on"`
	Skills         []string  `json:"skills"`
	PairOK         bool      `json:"pair_ok"`
	BookID         *string   `json:"book_id"`
	EasyApply      bool      `json:"easy_apply"`
	Ref            *string   `json:"ref"`
	PdfPage        *int      `json:"pdf_page"`
	Places         *int      `json:"places"`
	Topic          *string   `json:"topic"`
	Saved          bool      `json:"saved"`
	// MatchScore is how well the student's skills fit the offer (0-100); null when the student gave no skills.
	MatchScore *int `json:"match_score"`
}

// JobListResponse is the paginated result of GET /jobs.
type JobListResponse struct {
	Items    []JobSummaryResponse `json:"items"`
	Total    int                  `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"page_size"`
}

// JobResponse is the full job of GET /jobs/:id.
type JobResponse struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	Company        string    `json:"company"`
	Location       string    `json:"location"`
	ContractType   string    `json:"contract_type"`
	SourceURL      string    `json:"source_url"`
	Source         string    `json:"source"`
	Description    string    `json:"description"`
	PostedAt       time.Time `json:"posted_at"`
	StipendTND     *int      `json:"stipend_tnd"`
	DurationMonths *int      `json:"duration_months"`
	WorkMode       *string   `json:"work_mode"`
	ClosesOn       *string   `json:"closes_on"`
	Skills         []string  `json:"skills"`
	PairOK         bool      `json:"pair_ok"`
	BookID         *string   `json:"book_id"`
	EasyApply      bool      `json:"easy_apply"`
	StartsOn       *string   `json:"starts_on"`
	Ref            *string   `json:"ref"`
	PdfPage        *int      `json:"pdf_page"`
	Places         *int      `json:"places"`
	Topic          *string   `json:"topic"`
	Saved          bool      `json:"saved"`
	// CompanyDomain is the company's own site read from its apply address or its offer link ("" when unknown): the
	// student's recruiter lookup goes to this company, not to a namesake.
	CompanyDomain string `json:"company_domain"`
	// Book is the PFE book the offer comes from (null when it does not come from one).
	Book      *BookBrief `json:"book"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// PublicJobResponse is a published offer as anyone with its link sees it (screen 7.2), with no account: no
// saved state, no recruiter address. Closed is true once its closing day is past.
type PublicJobResponse struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Company  string `json:"company"`
	Location string `json:"location"`
	// City is the city students pick offers by (services.cityOf): a governorate seat, « Télétravail », « À l'étranger »
	// or "".
	City string `json:"city"`
	// CountryCode is the ISO 3166-1 alpha-2 code of the country its location names (services.countryCodeOf), "" when
	// unknown or remote: the country search engines read in its structured data.
	CountryCode    string   `json:"country_code"`
	ContractType   string   `json:"contract_type"`
	Source         string   `json:"source"`
	Description    string   `json:"description"`
	StipendTND     *int     `json:"stipend_tnd"`
	DurationMonths *int     `json:"duration_months"`
	WorkMode       *string  `json:"work_mode"`
	ClosesOn       *string  `json:"closes_on"`
	StartsOn       *string  `json:"starts_on"`
	Skills         []string `json:"skills"`
	PairOK         bool     `json:"pair_ok"`
	EasyApply      bool     `json:"easy_apply"`
	Topic          *string  `json:"topic"`
	// BookCompany and BookTitle name the PFE book the offer comes from ("" when none).
	BookCompany string `json:"book_company"`
	BookTitle   string `json:"book_title"`
	// BookID and PdfPage are the book and its page the topic was read from (nil when none or not shown).
	BookID  *string `json:"book_id"`
	PdfPage *int    `json:"pdf_page"`
	Closed  bool    `json:"closed"`
	// PostedAt is when the offer was posted (search engines show it as the date of the job posting).
	PostedAt time.Time `json:"posted_at"`
}

// PublicJobIndexResponse is GET /public/jobs: the published offers still open, for the sitemap of the site.
type PublicJobIndexResponse struct {
	Items []PublicJobIndexItem `json:"items"`
}

type PublicJobIndexItem struct {
	ID        string    `json:"id"`
	UpdatedAt time.Time `json:"updated_at"`
}

// JobCountsResponse feeds the offers screen header and tabs: « 214 sujets ouverts · 38 pour ton CV · 6 nouveaux aujourd'hui ».
type JobCountsResponse struct {
	Open     int `json:"open"`
	ForYou   int `json:"for_you"`
	Saved    int `json:"saved"`
	NewToday int `json:"new_today"`
}

// SimilarJobsQuery is the query string of GET /jobs/:id/similar.
type SimilarJobsQuery struct {
	Limit int `form:"limit" binding:"omitempty,min=1,max=12"`
}

// IngestJobItem is one pushed job. Items are validated individually by the service so one bad item does not fail the batch.
type IngestJobItem struct {
	Title        string `json:"title"`
	Company      string `json:"company"`
	Location     string `json:"location"`
	ContractType string `json:"contract_type"`
	SourceURL    string `json:"source_url"`
	Description  string `json:"description"`
	PostedAt     string `json:"posted_at"` // RFC3339 or YYYY-MM-DD, optional
	// PFE fields, all optional.
	StipendTND     *int     `json:"stipend_tnd"`     // monthly stipend in TND, 0 = unpaid
	DurationMonths *int     `json:"duration_months"` // 1 to 12
	WorkMode       string   `json:"work_mode"`       // on_site|hybrid|remote, aliases accepted (sur place, hybride, à distance...)
	StartsOn       string   `json:"starts_on"`       // YYYY-MM-DD
	ClosesOn       string   `json:"closes_on"`       // YYYY-MM-DD
	Skills         []string `json:"skills"`          // up to 30, each up to 50 characters
	PairOK         bool     `json:"pair_ok"`         // open to a pair of students (binome)
	BookID         string   `json:"book_id"`         // PFE book uuid
	ApplyEmail     string   `json:"apply_email"`     // enables 1-click apply
	// Book topic fields, all optional.
	Ref     string `json:"ref"`      // reference in the book, e.g. NP-01
	PdfPage *int   `json:"pdf_page"` // page of the book PDF, 1 to 500
	Places  *int   `json:"places"`   // number of students taken, 1 to 50
	Topic   string `json:"topic"`    // embedded|web|mobile|data|cloud|security|networks
}

// IngestJobsRequest is the validated body of POST /internal/jobs/ingest.
type IngestJobsRequest struct {
	Source string          `json:"source" binding:"required,max=100"`
	Jobs   []IngestJobItem `json:"jobs" binding:"required,max=500"`
	// Publish shows new offers to students at once (already checked, e.g. a PFE book an admin imported);
	// otherwise they wait in the review queue.
	Publish bool `json:"publish"`
}

// IngestError reports why the job at Index was rejected.
type IngestError struct {
	Index  int    `json:"index"`
	Reason string `json:"reason"`
}

// IngestJobsResponse summarises an ingest call.
type IngestJobsResponse struct {
	Received int           `json:"received"`
	Inserted int           `json:"inserted"`
	Updated  int           `json:"updated"`
	Rejected int           `json:"rejected"`
	Errors   []IngestError `json:"errors"`
}

// CleanupExpiredQuery is the query string of DELETE /internal/jobs/expired.
type CleanupExpiredQuery struct {
	OlderThanDays int `form:"older_than_days"`
}

// CleanupExpiredResponse is the result of the cleanup.
type CleanupExpiredResponse struct {
	Deleted int64 `json:"deleted"`
}

// ApplyInfoResponse is GET /internal/jobs/:id: what email-api needs to send an application. It carries the
// recruiter's address, so it is internal only.
type ApplyInfoResponse struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Company     string `json:"company"`
	Location    string `json:"location"`
	Description string `json:"description"`
	ApplyEmail  string `json:"apply_email"`
	// ClosesOn is the deadline as YYYY-MM-DD, empty when the offer has none.
	ClosesOn string `json:"closes_on"`
	// Open is false once the deadline has passed.
	Open bool `json:"open"`
}

// PublicOffersQuery is GET /public/offers: an optional city or company (slug or name), the search and filters of the
// public list (words, paid, remote or hybrid, from a PFE book, duration, order) and the page (from 1).
type PublicOffersQuery struct {
	City    string `form:"city"`
	Company string `form:"company"`
	Page    int    `form:"page"`
	Q       string `form:"q" binding:"max=100"`
	Paid    bool   `form:"paid"`
	Remote  bool   `form:"remote"`
	Book    bool   `form:"book"`
	Months  string `form:"months" binding:"omitempty,oneof=1-3 4-6 7+"`
	Sort    string `form:"sort" binding:"omitempty,oneof=recent closing"`
}

// PublicOffersResponse is a public list page: published offers still open, newest first, with every city and
// company that has some (for the links between pages) and, when filtered, the city or company asked for.
type PublicOffersResponse struct {
	Items     []PublicOfferItem `json:"items"`
	Total     int               `json:"total"`
	Page      int               `json:"page"`
	PageSize  int               `json:"page_size"`
	City      *PublicFacet      `json:"city,omitempty"`
	Company   *PublicFacet      `json:"company,omitempty"`
	Cities    []PublicFacet     `json:"cities"`
	Companies []PublicFacet     `json:"companies"`
	// Countries are the countries of every open offer (« Tunisie », « France »…), most offers first.
	Countries []PublicFacet `json:"countries"`
	// AllTotal is how many offers are open on the whole board; Books how many PFE books they come from.
	AllTotal int `json:"all_total"`
	Books    int `json:"books"`
	// TopCompanies and Skills are the companies and the skills most present in this list (all, one city, one
	// company): at most publicTopCompanies and publicTopSkills.
	TopCompanies []PublicFacet `json:"top_companies"`
	Skills       []PublicFacet `json:"skills"`
	// Book is the PFE book most of a company's offers come from (only with a company filter, nil without one).
	Book *PublicBook `json:"book,omitempty"`
}

// PublicBook is the PFE book behind a company's offers: how many of its topics are open and the earliest deadline.
type PublicBook struct {
	ID       string  `json:"id"`
	Topics   int     `json:"topics"`
	ClosesOn *string `json:"closes_on"`
}

// PublicOfferItem is an offer in a public list: what anyone may read, never the recruiter's address or the source link.
type PublicOfferItem struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Company  string `json:"company"`
	Location string `json:"location"`
	// City is the city students pick offers by (services.cityOf), the one its /offres/ville page lists it under.
	City           string    `json:"city"`
	Snippet        string    `json:"snippet"`
	PostedAt       time.Time `json:"posted_at"`
	StipendTND     *int      `json:"stipend_tnd"`
	DurationMonths *int      `json:"duration_months"`
	WorkMode       *string   `json:"work_mode"`
	ClosesOn       *string   `json:"closes_on"`
	Skills         []string  `json:"skills"`
	EasyApply      bool      `json:"easy_apply"`
	// Country is the country its location names (services.countryNameOf), "" when unknown or remote.
	Country string `json:"country"`
	// FromBook says the offer is a topic of a PFE book.
	FromBook bool `json:"from_book"`
}

// PublicFacet is a city or a company with how many open offers it has.
type PublicFacet struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	// Books is how many of those offers are topics of a PFE book (companies only; 0 is left out).
	Books int `json:"books,omitempty"`
	// Latest is when the newest of those offers was published (cities and companies; a sitemap's lastmod).
	Latest *time.Time `json:"latest,omitempty"`
}
