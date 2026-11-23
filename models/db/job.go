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
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time `db:"updated_at" json:"updated_at"`
}

// JobSummary is a list row: a 300-char snippet instead of the full description.
type JobSummary struct {
	ID           string    `db:"id"`
	Title        string    `db:"title"`
	Company      string    `db:"company"`
	Location     string    `db:"location"`
	ContractType string    `db:"contract_type"`
	SourceURL    string    `db:"source_url"`
	Source       string    `db:"source"`
	Snippet      string    `db:"snippet"`
	PostedAt     time.Time `db:"posted_at"`
}

// JobFilter holds validated search criteria for the repository.
type JobFilter struct {
	Query        string
	Location     string
	ContractType string
	PostedAfter  *time.Time
	Relevance    bool
	Limit        int
	Offset       int
}
