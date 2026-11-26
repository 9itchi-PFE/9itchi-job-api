package repositories

import (
	"context"
	"time"

	"9itchi-job-api/models/db"

	"github.com/jackc/pgx/v5"
)

// SourceRepository stores the careers pages the collector reads and the record of each run.
type SourceRepository interface {
	List(ctx context.Context) ([]*db.Source, error)
	GetByID(ctx context.Context, id string) (*db.Source, error)
	Create(ctx context.Context, s *db.Source) (*db.Source, error)
	// Update replaces the editable fields (company, URL, kind, board, places, frequency, enabled, note, monthly cap).
	Update(ctx context.Context, s *db.Source) (*db.Source, error)
	Delete(ctx context.Context, id string) error
	// Due lists the enabled sources whose last run is older than their frequency, on time now; a paused source, or one
	// whose calls of the month reached its cap, is not due.
	Due(ctx context.Context, now time.Time) ([]*db.Source, error)
	// Claim marks a source running; false when it is already running (a run older than an hour is taken for dead).
	Claim(ctx context.Context, id string) (bool, error)
	// Finish records the end of a run on the source; res.Calls is added to the calls of the month.
	Finish(ctx context.Context, id string, res db.RunResult) error
	// Record stores one run.
	Record(ctx context.Context, run db.Run) error
}

type sourceRepository struct {
	store *Store
}

func NewSourceRepository(store *Store) SourceRepository {
	return &sourceRepository{store: store}
}

const sourceColumns = `id, company, careers_url, kind, board, places, every_hours, enabled, state, last_run_at, last_found, last_new,
  last_error, note, cursor, blocked_until, fail_count, monthly_cap, calls_month, calls_used, created_at, updated_at`

func (r *sourceRepository) collect(ctx context.Context, sql string, args ...any) ([]*db.Source, error) {
	rows, err := r.store.Conn(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[db.Source])
	return out, MapError(err)
}

func (r *sourceRepository) one(ctx context.Context, sql string, args ...any) (*db.Source, error) {
	rows, err := r.store.Conn(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.Source])
	return out, MapError(err)
}

func (r *sourceRepository) List(ctx context.Context) ([]*db.Source, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	return r.collect(ctx, `SELECT `+sourceColumns+` FROM job_sources ORDER BY lower(company), id`)
}

func (r *sourceRepository) GetByID(ctx context.Context, id string) (*db.Source, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	return r.one(ctx, `SELECT `+sourceColumns+` FROM job_sources WHERE id = $1`, id)
}

func (r *sourceRepository) Create(ctx context.Context, s *db.Source) (*db.Source, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	return r.one(ctx, `
INSERT INTO job_sources (company, careers_url, kind, board, places, every_hours, enabled, note, monthly_cap)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING `+sourceColumns,
		s.Company, s.CareersURL, s.Kind, s.Board, placesOrEmpty(s.Places), s.EveryHours, s.Enabled, s.Note, s.MonthlyCap)
}

func (r *sourceRepository) Update(ctx context.Context, s *db.Source) (*db.Source, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	return r.one(ctx, `
UPDATE job_sources SET company = $2, careers_url = $3, kind = $4, board = $5, places = $6, every_hours = $7, enabled = $8, note = $9,
  monthly_cap = $10, updated_at = now()
WHERE id = $1 RETURNING `+sourceColumns,
		s.ID, s.Company, s.CareersURL, s.Kind, s.Board, placesOrEmpty(s.Places), s.EveryHours, s.Enabled, s.Note, s.MonthlyCap)
}

func (r *sourceRepository) Delete(ctx context.Context, id string) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	tag, err := r.store.Conn(ctx).Exec(ctx, `DELETE FROM job_sources WHERE id = $1`, id)
	if err != nil {
		return MapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *sourceRepository) Due(ctx context.Context, now time.Time) ([]*db.Source, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	return r.collect(ctx, `
SELECT `+sourceColumns+` FROM job_sources
WHERE enabled AND (state <> 'running' OR updated_at < $1::timestamptz - interval '1 hour')
  AND (last_run_at IS NULL OR last_run_at + make_interval(hours => every_hours) <= $1)
  AND (blocked_until IS NULL OR blocked_until <= $1)
  AND (monthly_cap = 0 OR calls_month IS DISTINCT FROM date_trunc('month', $1::timestamptz)::date OR calls_used < monthly_cap)
ORDER BY last_run_at NULLS FIRST, id`, now)
}

func (r *sourceRepository) Claim(ctx context.Context, id string) (bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	tag, err := r.store.Conn(ctx).Exec(ctx, `
UPDATE job_sources SET state = 'running', updated_at = now()
WHERE id = $1 AND (state <> 'running' OR updated_at < now() - interval '1 hour')`, id)
	if err != nil {
		return false, MapError(err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *sourceRepository) Finish(ctx context.Context, id string, res db.RunResult) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx, `
UPDATE job_sources SET state = $2, last_run_at = now(), last_found = $3, last_new = $4, last_error = left($5, 300),
  cursor = $6, blocked_until = $7, fail_count = least($8, 1000),
  calls_used = CASE WHEN calls_month = date_trunc('month', now())::date THEN calls_used + $9 ELSE $9 END,
  calls_month = date_trunc('month', now())::date, updated_at = now()
WHERE id = $1`, id, res.State, res.Found, res.Inserted, res.Error, res.Cursor, res.BlockedUntil, res.FailCount, res.Calls)
	return MapError(err)
}

func (r *sourceRepository) Record(ctx context.Context, run db.Run) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx, `
INSERT INTO collect_runs (source_id, kind, finished_at, found, inserted, duplicates, removed, error)
VALUES ($1, $2, now(), $3, $4, $5, $6, left($7, 300))`, run.SourceID, run.Kind, run.Found, run.Inserted, run.Duplicates, run.Removed, run.Error)
	return MapError(err)
}

func placesOrEmpty(p []string) []string {
	if p == nil {
		return []string{}
	}
	return p
}
