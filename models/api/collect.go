package api

import "time"

// SourceRequest is the body of POST /admin/sources and PATCH /admin/sources/:id. Kind is guessed from the URL when empty.
type SourceRequest struct {
	Company    string   `json:"company" binding:"required,max=200"`
	CareersURL string   `json:"careers_url" binding:"required,url,max=2000"`
	Kind       string   `json:"kind" binding:"omitempty,oneof=lever lever_eu greenhouse recruitee workable smartrecruiters page tanitjobs keejob remoteok remotive himalayas jobicy arbeitnow landingjobs weworkremotely adzuna jsearch theirstack careerjet"`
	Board      string   `json:"board" binding:"max=100"`
	Places     []string `json:"places" binding:"max=20,dive,max=60"`
	EveryHours int      `json:"every_hours" binding:"omitempty,min=1,max=720"`
	Enabled    *bool    `json:"enabled"`
	Note       string   `json:"note" binding:"max=500"`
	// MonthlyCap bounds the paid calls of a keyed board in a month (0 = no cap).
	MonthlyCap int `json:"monthly_cap" binding:"min=0,max=1000000"`
}

// SourceResponse is one source with the result of its last run.
type SourceResponse struct {
	ID         string     `json:"id"`
	Company    string     `json:"company"`
	CareersURL string     `json:"careers_url"`
	Kind       string     `json:"kind"`
	Board      string     `json:"board"`
	Places     []string   `json:"places"`
	EveryHours int        `json:"every_hours"`
	Enabled    bool       `json:"enabled"`
	State      string     `json:"state"`
	LastRunAt  *time.Time `json:"last_run_at"`
	LastFound  int        `json:"last_found"`
	LastNew    int        `json:"last_new"`
	LastError  string     `json:"last_error"`
	Note       string     `json:"note"`
	// Boards: paused until blocked_until after fail_count failures; calls_used paid calls this month out of monthly_cap.
	BlockedUntil *time.Time `json:"blocked_until"`
	FailCount    int        `json:"fail_count"`
	MonthlyCap   int        `json:"monthly_cap"`
	CallsUsed    int        `json:"calls_used"`
}

// CollectStats are the four figures of the « Collectes » screen plus the offers waiting for review.
type CollectStats struct {
	Online         int `json:"online"`
	OnlineFromBook int `json:"online_from_book"`
	New24h         int `json:"new_24h"`
	Duplicates24h  int `json:"duplicates_24h"`
	Expired24h     int `json:"expired_24h"`
	Pending        int `json:"pending"`
}

// SourcesResponse is GET /admin/sources.
type SourcesResponse struct {
	Stats CollectStats     `json:"stats"`
	Items []SourceResponse `json:"items"`
}

// RunDueResponse is POST /internal/sources/run-due and /admin/sources/run-all: how many sources started, and how many
// were left out (run-all: paused, at their cap, already running, or a board without its key).
type RunDueResponse struct {
	Started int `json:"started"`
	Skipped int `json:"skipped,omitempty"`
}

// ImportPostRequest is POST /admin/jobs/import: a LinkedIn post (or any offer text) pasted by an admin, and its link.
type ImportPostRequest struct {
	URL     string `json:"url" binding:"required,url,max=2048"`
	Text    string `json:"text" binding:"required,max=40000"`
	Company string `json:"company" binding:"max=200"`
}

// ReviewQuery is GET /admin/jobs: the review tabs (« À vérifier », « Date dépassée », « Masquées »).
type ReviewQuery struct {
	Tab string `form:"tab" binding:"omitempty,oneof=pending expired hidden"`
	// SourceID and Origin narrow the list (and the badges) to one collected source or one origin.
	SourceID string `form:"source_id" binding:"omitempty,uuid"`
	Origin   string `form:"origin" binding:"omitempty,oneof=feed site link book board"`
	// Q keeps offers whose title or company contains it (case and accents aside); the tab counts follow it.
	Q        string `form:"q" binding:"max=100"`
	Page     int    `form:"page" binding:"omitempty,min=1"`
	PageSize int    `form:"page_size" binding:"omitempty,min=1,max=100"`
}

// ReviewItem is one offer of the review list.
type ReviewItem struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Company      string    `json:"company"`
	Origin       string    `json:"origin"`
	ReviewStatus string    `json:"review_status"`
	ClosesOn     *string   `json:"closes_on"`
	CreatedAt    time.Time `json:"created_at"`
	// ReviewNote says why the automatic publishing left the offer pending.
	ReviewNote *string `json:"review_note,omitempty"`
}

// ReviewCounts are the badges of the review tabs.
type ReviewCounts struct {
	Pending int `json:"pending"`
	Expired int `json:"expired"`
	Hidden  int `json:"hidden"`
}

// ReviewListResponse is GET /admin/jobs.
type ReviewListResponse struct {
	Items    []ReviewItem `json:"items"`
	Total    int          `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"page_size"`
	Counts   ReviewCounts `json:"counts"`
}

// ReviewCheck is one automatic check of an offer (« L'entreprise existe et est vérifiée »...). Key names it for the UI.
type ReviewCheck struct {
	Key string `json:"key"`
	OK  bool   `json:"ok"`
}

// ReviewJobResponse is GET /admin/jobs/:id: the full offer, where it comes from and its checks.
type ReviewJobResponse struct {
	JobResponse
	ReviewStatus string        `json:"review_status"`
	Origin       string        `json:"origin"`
	ApplyEmail   *string       `json:"apply_email"`
	Checks       []ReviewCheck `json:"checks"`
	// ReviewNote says why the automatic publishing left the offer pending.
	ReviewNote *string `json:"review_note,omitempty"`
}

// EditJobRequest is PATCH /admin/jobs/:id (« Modifier »): every editable field, as it should be.
type EditJobRequest struct {
	Title          string   `json:"title" binding:"required,max=300"`
	Company        string   `json:"company" binding:"required,max=200"`
	Location       string   `json:"location" binding:"max=200"`
	Description    string   `json:"description" binding:"max=100000"`
	StipendTND     *int     `json:"stipend_tnd" binding:"omitempty,min=0,max=100000"`
	DurationMonths *int     `json:"duration_months" binding:"omitempty,min=1,max=12"`
	WorkMode       string   `json:"work_mode" binding:"omitempty,oneof=on_site hybrid remote"`
	StartsOn       string   `json:"starts_on" binding:"omitempty,datetime=2006-01-02"`
	ClosesOn       string   `json:"closes_on" binding:"omitempty,datetime=2006-01-02"`
	Skills         []string `json:"skills" binding:"max=30,dive,max=50"`
	PairOK         bool     `json:"pair_ok"`
	Topic          string   `json:"topic" binding:"omitempty,oneof=embedded web mobile data cloud security networks"`
	ApplyEmail     string   `json:"apply_email" binding:"omitempty,email,max=254"`
}
