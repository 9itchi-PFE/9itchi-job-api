package db

import "time"

// ClosingAlert is a saved offer that closes soon, claimed for one reminder.
type ClosingAlert struct {
	UserID   string    `db:"user_id"`
	JobID    string    `db:"job_id"`
	Title    string    `db:"title"`
	Company  string    `db:"company"`
	ClosesOn time.Time `db:"closes_on"`
}

// DigestClaim is a student claimed for the digest of new offers: what they want, and when they were last told
// (nil: never).
type DigestClaim struct {
	Preferences
	Previous *time.Time `db:"previous"`
}
