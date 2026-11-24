package repositories

import (
	"context"
	"time"

	"9itchi-job-api/models/db"

	"github.com/jackc/pgx/v5"
)

// AlertRepository hands out, once each, the alerts raised for students: a saved offer that closes soon, and the
// digest of new offers. A claim marks the row first, so several instances never raise the same alert twice.
type AlertRepository interface {
	// ClaimClosing marks and returns, at most limit at a time, the saved offers that are published, close between
	// from and until (both days included) and were not reminded yet. A saved offer is reminded once.
	ClaimClosing(ctx context.Context, from, until time.Time, limit int) ([]db.ClosingAlert, error)
	// ReleaseClosing undoes a claim whose reminder could not be raised, so that it is tried again.
	ReleaseClosing(ctx context.Context, userID, jobID string) error
	// ClaimDigests marks as told now and returns, at most limit at a time, the students with preferences who were
	// never told or were last told before the given time.
	ClaimDigests(ctx context.Context, before time.Time, limit int) ([]db.DigestClaim, error)
	// ReleaseDigest puts back when a student was last told, after a digest that could not be raised.
	ReleaseDigest(ctx context.Context, userID string, previous *time.Time) error
}

type alertRepository struct {
	store *Store
}

func NewAlertRepository(store *Store) AlertRepository {
	return &alertRepository{store: store}
}

func (r *alertRepository) ClaimClosing(ctx context.Context, from, until time.Time, limit int) ([]db.ClosingAlert, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `WITH due AS (
  SELECT s.user_id, s.job_id, j.title, j.company, j.closes_on
  FROM saved_jobs s JOIN jobs j ON j.id = s.job_id
  WHERE s.closing_reminded_at IS NULL AND j.review_status = 'published' AND j.closes_on BETWEEN $1::date AND $2::date
  ORDER BY j.closes_on, s.created_at
  LIMIT $3
  FOR UPDATE OF s SKIP LOCKED
)
UPDATE saved_jobs s SET closing_reminded_at = now() FROM due
WHERE s.user_id = due.user_id AND s.job_id = due.job_id
RETURNING due.user_id, due.job_id, due.title, due.company, due.closes_on`, from, until, limit)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[db.ClosingAlert])
	return out, MapError(err)
}

func (r *alertRepository) ReleaseClosing(ctx context.Context, userID, jobID string) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx, `UPDATE saved_jobs SET closing_reminded_at = NULL WHERE user_id = $1 AND job_id = $2`, userID, jobID)
	return MapError(err)
}

func (r *alertRepository) ClaimDigests(ctx context.Context, before time.Time, limit int) ([]db.DigestClaim, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `WITH due AS (
  SELECT user_id, matches_notified_at AS previous
  FROM job_preferences
  WHERE matches_notified_at IS NULL OR matches_notified_at < $1
  ORDER BY matches_notified_at NULLS FIRST
  LIMIT $2
  FOR UPDATE SKIP LOCKED
)
UPDATE job_preferences p SET matches_notified_at = now() FROM due
WHERE p.user_id = due.user_id
RETURNING p.user_id, p.topics, p.skills, p.places, p.work_modes, p.start_month, p.durations, p.updated_at, due.previous`, before, limit)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[db.DigestClaim])
	return out, MapError(err)
}

func (r *alertRepository) ReleaseDigest(ctx context.Context, userID string, previous *time.Time) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx, `UPDATE job_preferences SET matches_notified_at = $2 WHERE user_id = $1`, userID, previous)
	return MapError(err)
}
