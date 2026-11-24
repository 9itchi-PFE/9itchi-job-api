package db

import "time"

// Preferences is a job_preferences row.
type Preferences struct {
	UserID         string     `db:"user_id"`
	Topics         []string   `db:"topics"`
	Skills         []string   `db:"skills"`
	Places         []string   `db:"places"`
	WorkMode       *string    `db:"work_mode"`
	StartMonth     *time.Time `db:"start_month"`
	DurationMonths *int       `db:"duration_months"`
	PaidOnly       *bool      `db:"paid_only"`
	Team           *string    `db:"team"`
	UpdatedAt      time.Time  `db:"updated_at"`
}
