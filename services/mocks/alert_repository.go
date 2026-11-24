package mocks

import (
	"context"
	"time"

	"9itchi-job-api/models/db"
)

// AlertRepository is a hand-written mock of repositories.AlertRepository. It records what was released.
type AlertRepository struct {
	ClaimClosingFn func(ctx context.Context, from, until time.Time, limit int) ([]db.ClosingAlert, error)
	ClaimDigestsFn func(ctx context.Context, before time.Time, limit int) ([]db.DigestClaim, error)
	ReleaseErr     error
	// ReleasedClosing holds "user/job" keys; ReleasedDigests maps a user to the time put back.
	ReleasedClosing []string
	ReleasedDigests map[string]*time.Time
}

func (m *AlertRepository) ClaimClosing(ctx context.Context, from, until time.Time, limit int) ([]db.ClosingAlert, error) {
	return m.ClaimClosingFn(ctx, from, until, limit)
}

func (m *AlertRepository) ReleaseClosing(_ context.Context, userID, jobID string) error {
	m.ReleasedClosing = append(m.ReleasedClosing, userID+"/"+jobID)
	return m.ReleaseErr
}

func (m *AlertRepository) ClaimDigests(ctx context.Context, before time.Time, limit int) ([]db.DigestClaim, error) {
	return m.ClaimDigestsFn(ctx, before, limit)
}

func (m *AlertRepository) ReleaseDigest(_ context.Context, userID string, previous *time.Time) error {
	if m.ReleasedDigests == nil {
		m.ReleasedDigests = map[string]*time.Time{}
	}
	m.ReleasedDigests[userID] = previous
	return m.ReleaseErr
}
