package api

import "time"

// ListJobsQuery is the query string of GET /jobs.
type ListJobsQuery struct {
	Q            string `form:"q" binding:"omitempty,max=200"`
	Location     string `form:"location" binding:"omitempty,max=200"`
	ContractType string `form:"contract_type" binding:"omitempty,oneof=full_time part_time contract internship freelance other"`
	PostedAfter  string `form:"posted_after" binding:"omitempty,datetime=2006-01-02"`
	Sort         string `form:"sort" binding:"omitempty,oneof=date relevance"`
	Page         int    `form:"page" binding:"omitempty,min=1"`
	PageSize     int    `form:"page_size" binding:"omitempty,min=1,max=100"`
}

// JobSummaryResponse is a list item (snippet only, no full description).
type JobSummaryResponse struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Company      string    `json:"company"`
	Location     string    `json:"location"`
	ContractType string    `json:"contract_type"`
	SourceURL    string    `json:"source_url"`
	Source       string    `json:"source"`
	Snippet      string    `json:"snippet"`
	PostedAt     time.Time `json:"posted_at"`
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
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	Company      string    `json:"company"`
	Location     string    `json:"location"`
	ContractType string    `json:"contract_type"`
	SourceURL    string    `json:"source_url"`
	Source       string    `json:"source"`
	Description  string    `json:"description"`
	PostedAt     time.Time `json:"posted_at"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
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
}

// IngestJobsRequest is the validated body of POST /internal/jobs/ingest.
type IngestJobsRequest struct {
	Source string          `json:"source" binding:"required,max=100"`
	Jobs   []IngestJobItem `json:"jobs" binding:"required,max=500"`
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
