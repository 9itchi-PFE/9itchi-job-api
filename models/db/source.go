package db

import "time"

// Source maps table job_sources: one company careers page read by the collector.
type Source struct {
	ID         string     `db:"id"`
	Company    string     `db:"company"`
	CareersURL string     `db:"careers_url"`
	Kind       string     `db:"kind"`
	Board      string     `db:"board"`
	Places     []string   `db:"places"`
	EveryHours int        `db:"every_hours"`
	Enabled    bool       `db:"enabled"`
	State      string     `db:"state"`
	LastRunAt  *time.Time `db:"last_run_at"`
	LastFound  int        `db:"last_found"`
	LastNew    int        `db:"last_new"`
	LastError  string     `db:"last_error"`
	Note       string     `db:"note"`
	// Boards: where the next run starts, the pause after failures, and the monthly cap of paid calls (0 = none).
	Cursor       int        `db:"cursor"`
	BlockedUntil *time.Time `db:"blocked_until"`
	FailCount    int        `db:"fail_count"`
	MonthlyCap   int        `db:"monthly_cap"`
	CallsMonth   *time.Time `db:"calls_month"`
	CallsUsed    int        `db:"calls_used"`
	CreatedAt    time.Time  `db:"created_at"`
	UpdatedAt    time.Time  `db:"updated_at"`
}

// RunResult is what a run leaves on its source: its state and figures, the cursor, the pause and the paid calls made.
type RunResult struct {
	State        string
	Found        int
	Inserted     int
	Error        string
	Cursor       int
	BlockedUntil *time.Time
	FailCount    int
	Calls        int
}

// Source states.
const (
	SourceIdle    = "idle"
	SourceRunning = "running"
	SourceOK      = "ok"
	SourceError   = "error"
)

// Run is one row of collect_runs: a collection of one source, or the nightly cleanup.
type Run struct {
	ID         int64
	SourceID   *string
	Kind       string
	Found      int
	Inserted   int
	Duplicates int
	Removed    int
	Error      string
}

// CollectStats are the four figures of the « Collectes » screen.
type CollectStats struct {
	Online         int `db:"online"`
	OnlineFromBook int `db:"online_from_book"`
	New24h         int `db:"new_24h"`
	Duplicates24h  int `db:"duplicates_24h"`
	Expired        int `db:"expired"`
	Pending        int `db:"pending"`
}
