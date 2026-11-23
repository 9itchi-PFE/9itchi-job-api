package db

import "time"

// Job maps table jobs.
type Job struct {
	ID           string    `db:"id" json:"id"`
	Title        string    `db:"title" json:"title"`
	Company      string    `db:"company" json:"company"`
	Location     string    `db:"location" json:"location"`
	ContractType string    `db:"contract_type" json:"contract_type"`
	SourceURL    string    `db:"source_url" json:"source_url"`
	Description  string    `db:"description" json:"description"`
	PostedAt     time.Time `db:"posted_at" json:"posted_at"`
	Hash         string    `db:"hash" json:"hash"`
	CreatedAt    time.Time `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time `db:"updated_at" json:"updated_at"`
}
