package repositories

import (
	"context"

	"9itchi-job-api/models/db"

	"github.com/jackc/pgx/v5"
)

// PreferencesRepository stores what each student wants (one row per user).
type PreferencesRepository interface {
	Get(ctx context.Context, userID string) (*db.Preferences, error)
	Save(ctx context.Context, p *db.Preferences) (*db.Preferences, error)
}

type preferencesRepository struct {
	store *Store
}

func NewPreferencesRepository(store *Store) PreferencesRepository {
	return &preferencesRepository{store: store}
}

const preferencesColumns = `user_id, topics, skills, places, work_mode, start_month, duration_months, paid_only, team, updated_at`

func (r *preferencesRepository) Get(ctx context.Context, userID string) (*db.Preferences, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT `+preferencesColumns+` FROM job_preferences WHERE user_id = $1`, userID)
	if err != nil {
		return nil, MapError(err)
	}
	p, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.Preferences])
	return p, MapError(err)
}

func (r *preferencesRepository) Save(ctx context.Context, p *db.Preferences) (*db.Preferences, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `INSERT INTO job_preferences
  (user_id, topics, skills, places, work_mode, start_month, duration_months, paid_only, team)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (user_id) DO UPDATE SET topics = EXCLUDED.topics, skills = EXCLUDED.skills, places = EXCLUDED.places,
  work_mode = EXCLUDED.work_mode, start_month = EXCLUDED.start_month, duration_months = EXCLUDED.duration_months,
  paid_only = EXCLUDED.paid_only, team = EXCLUDED.team, updated_at = now()
RETURNING `+preferencesColumns,
		p.UserID, p.Topics, p.Skills, p.Places, p.WorkMode, p.StartMonth, p.DurationMonths, p.PaidOnly, p.Team)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.Preferences])
	return out, MapError(err)
}
