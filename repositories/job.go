package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"9itchi-job-api/models/db"

	"github.com/jackc/pgx/v5"
)

// JobRepository is the only layer that touches PostgreSQL for job data.
type JobRepository interface {
	// Search returns one page of summaries plus the total matching count.
	Search(ctx context.Context, f db.JobFilter) ([]*db.JobSummary, int, error)
	GetByID(ctx context.Context, id string) (*db.Job, error)
	// Upsert inserts a job or, on hash conflict, refreshes posted_at/description only if the new posted_at is newer.
	// Both flags false means a duplicate that was not newer.
	Upsert(ctx context.Context, j *db.Job) (inserted, updated bool, err error)
	// DeleteOlderThan removes jobs posted before cutoff and returns the count.
	DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}

type jobRepository struct {
	store *Store
}

func NewJobRepository(store *Store) JobRepository {
	return &jobRepository{store: store}
}

const summaryColumns = `id, title, company, location, contract_type, source_url, source, left(description, 300) AS snippet, posted_at,
  stipend_tnd, duration_months, work_mode, closes_on, skills, pair_ok, book_id, apply_email IS NOT NULL AS easy_apply`

const jobColumns = `id, title, company, location, contract_type, source_url, source, description, posted_at, hash,
  stipend_tnd, duration_months, work_mode, starts_on, closes_on, skills, pair_ok, book_id, apply_email, created_at, updated_at`

// likeEscaper escapes ILIKE wildcards in user input.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

func (r *jobRepository) Search(ctx context.Context, f db.JobFilter) ([]*db.JobSummary, int, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()

	var conds []string
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	qParam := ""
	if f.Query != "" {
		qParam = arg(f.Query)
		conds = append(conds, "search @@ websearch_to_tsquery('simple', "+qParam+")")
	}
	if f.Location != "" {
		conds = append(conds, "location ILIKE '%' || "+arg(likeEscaper.Replace(f.Location))+" || '%'")
	}
	if f.ContractType != "" {
		conds = append(conds, "contract_type = "+arg(f.ContractType))
	}
	if f.PostedAfter != nil {
		conds = append(conds, "posted_at >= "+arg(*f.PostedAfter))
	}
	if f.Paid {
		conds = append(conds, "stipend_tnd > 0")
	}
	if f.Flexible {
		conds = append(conds, "work_mode IN ('hybrid', 'remote')")
	}
	if f.EasyApply {
		conds = append(conds, "apply_email IS NOT NULL")
	}
	if f.PairOK {
		conds = append(conds, "pair_ok")
	}
	if len(f.Skills) > 0 {
		conds = append(conds, "(cardinality(skills) = 0 OR skills && "+arg(f.Skills)+"::text[])")
	}
	if len(f.Places) > 0 {
		patterns := make([]string, len(f.Places))
		for i, p := range f.Places {
			patterns[i] = "%" + likeEscaper.Replace(p) + "%"
		}
		place := "location ILIKE ANY(" + arg(patterns) + "::text[])"
		if f.AnyRemote {
			place = "(" + place + " OR work_mode = 'remote')"
		}
		conds = append(conds, place)
	} else if f.AnyRemote {
		conds = append(conds, "work_mode = 'remote'")
	}
	if f.WorkMode != "" {
		conds = append(conds, "(work_mode IS NULL OR work_mode = "+arg(f.WorkMode)+")")
	}
	if f.Duration > 0 {
		conds = append(conds, "(duration_months IS NULL OR duration_months = "+arg(f.Duration)+")")
	}
	if f.StartMonth != nil {
		conds = append(conds, "(starts_on IS NULL OR date_trunc('month', starts_on) = "+arg(*f.StartMonth)+"::date)")
	}
	if f.OpenOn != nil {
		conds = append(conds, "(closes_on IS NULL OR closes_on >= "+arg(*f.OpenOn)+"::date)")
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	if err := r.store.Conn(ctx).QueryRow(ctx, "SELECT count(*) FROM jobs"+where, args...).Scan(&total); err != nil {
		return nil, 0, MapError(err)
	}

	order := "posted_at DESC, id"
	if f.Relevance && qParam != "" {
		order = "ts_rank(search, websearch_to_tsquery('simple', " + qParam + ")) DESC, posted_at DESC, id"
	}
	query := "SELECT " + summaryColumns + " FROM jobs" + where +
		" ORDER BY " + order + " LIMIT " + arg(f.Limit) + " OFFSET " + arg(f.Offset)
	rows, err := r.store.Conn(ctx).Query(ctx, query, args...)
	if err != nil {
		return nil, 0, MapError(err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[db.JobSummary])
	if err != nil {
		return nil, 0, MapError(err)
	}
	return items, total, nil
}

func (r *jobRepository) GetByID(ctx context.Context, id string) (*db.Job, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT `+jobColumns+` FROM jobs WHERE id = $1`, id)
	if err != nil {
		return nil, MapError(err)
	}
	j, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.Job])
	return j, MapError(err)
}

func (r *jobRepository) Upsert(ctx context.Context, j *db.Job) (bool, bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var inserted bool
	err := r.store.Conn(ctx).QueryRow(ctx, `
INSERT INTO jobs (title, company, location, contract_type, source_url, source, description, posted_at, hash,
  stipend_tnd, duration_months, work_mode, starts_on, closes_on, skills, pair_ok, book_id, apply_email)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)
ON CONFLICT (hash) DO UPDATE SET
  posted_at = EXCLUDED.posted_at,
  description = EXCLUDED.description,
  stipend_tnd = EXCLUDED.stipend_tnd,
  duration_months = EXCLUDED.duration_months,
  work_mode = EXCLUDED.work_mode,
  starts_on = EXCLUDED.starts_on,
  closes_on = EXCLUDED.closes_on,
  skills = EXCLUDED.skills,
  pair_ok = EXCLUDED.pair_ok,
  book_id = EXCLUDED.book_id,
  apply_email = EXCLUDED.apply_email,
  updated_at = now()
WHERE EXCLUDED.posted_at > jobs.posted_at
RETURNING (xmax = 0) AS inserted`,
		j.Title, j.Company, j.Location, j.ContractType, j.SourceURL, j.Source, j.Description, j.PostedAt, j.Hash,
		j.StipendTND, j.DurationMonths, j.WorkMode, j.StartsOn, j.ClosesOn, skillsOrEmpty(j.Skills), j.PairOK, j.BookID, j.ApplyEmail,
	).Scan(&inserted)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// conflict and the existing row is as new or newer: untouched
			return false, false, nil
		}
		return false, false, MapError(err)
	}
	return inserted, !inserted, nil
}

func (r *jobRepository) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	tag, err := r.store.Conn(ctx).Exec(ctx, `DELETE FROM jobs WHERE posted_at < $1`, cutoff)
	if err != nil {
		return 0, MapError(err)
	}
	return tag.RowsAffected(), nil
}

// skillsOrEmpty keeps the NOT NULL skills column satisfied.
func skillsOrEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
