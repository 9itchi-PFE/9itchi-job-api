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
	// TopTerms: the topics and skills most students chose (lower-cased, most chosen first, then by name), at most limit.
	TopTerms(ctx context.Context, limit int) ([]string, error)
}

type preferencesRepository struct {
	store *Store
}

func NewPreferencesRepository(store *Store) PreferencesRepository {
	return &preferencesRepository{store: store}
}

const preferencesColumns = `user_id, topics, skills, places, work_modes, start_month, durations, updated_at`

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
  (user_id, topics, skills, places, work_modes, start_month, durations)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (user_id) DO UPDATE SET topics = EXCLUDED.topics, skills = EXCLUDED.skills, places = EXCLUDED.places,
  work_modes = EXCLUDED.work_modes, start_month = EXCLUDED.start_month, durations = EXCLUDED.durations, updated_at = now()
RETURNING `+preferencesColumns,
		p.UserID, p.Topics, p.Skills, p.Places, p.WorkModes, p.StartMonth, p.Durations)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.Preferences])
	return out, MapError(err)
}

func (r *preferencesRepository) TopTerms(ctx context.Context, limit int) ([]string, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT t FROM (
  SELECT lower(trim(t)) AS t FROM job_preferences, unnest(topics || skills) AS t
) x WHERE t <> '' GROUP BY t ORDER BY count(*) DESC, t LIMIT $1`, limit)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return out, MapError(err)
}
