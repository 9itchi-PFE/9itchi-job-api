package core

import "context"

// Plan quota keys read by job-api: on/off app sections like the resume-api cv_edit. 0 closes the section (402), any
// other value or a missing key opens it. The admin sets them per plan or per student (free grants) in payments-api.
const (
	QuotaAppBooks  = "app_books"
	QuotaAppAlerts = "app_alerts"
)

// QuotaSource reads the user's plan quotas (payments-api: active plan, else Free, with free grants laid over).
type QuotaSource interface {
	Quotas(ctx context.Context, userID string) (map[string]int, error)
}
