package db

import "time"

// Preferences is a job_preferences row.
type Preferences struct {
	UserID     string     `db:"user_id"`
	Topics     []string   `db:"topics"`
	Skills     []string   `db:"skills"`
	Places     []string   `db:"places"`
	WorkModes  []string   `db:"work_modes"`
	StartMonth *time.Time `db:"start_month"`
	Durations  []int16    `db:"durations"`
	UpdatedAt  time.Time  `db:"updated_at"`
}
