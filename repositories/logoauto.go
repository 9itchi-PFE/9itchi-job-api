package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"9itchi-job-api/models/db"

	"github.com/jackc/pgx/v5"
)

// sameCompany matches a column to a company key the way services.CompanyKey builds it.
const sameCompany = `lower(regexp_replace(btrim(%s), '\s+', ' ', 'g')) = $1`

// LogoAutoRepository keeps the logos found automatically and the companies whose logo is still to find.
type LogoAutoRepository interface {
	// Enqueue queues companies (key -> name) that have no logo, to try now; one already queued keeps its turn.
	Enqueue(ctx context.Context, companies map[string]string) error
	// Due is up to limit queued companies whose turn has come and that still have no logo, oldest turn first.
	Due(ctx context.Context, now time.Time, limit int) ([]db.LogoAttempt, error)
	// Tries is how many searches of a company missed (0 when it is not queued).
	Tries(ctx context.Context, key string) (int, error)
	// Missed records a missed search: tries, the next turn and the last source tried.
	Missed(ctx context.Context, key, company string, tries int, next time.Time, lastSource string) error
	// Done takes a company off the queue.
	Done(ctx context.Context, key string) error
	// Source is where a company's logo came from (ErrNotFound when it has none).
	Source(ctx context.Context, key string) (string, error)
	// SetAuto stores a found logo, unless the company has one an admin uploaded (ErrConflict).
	SetAuto(ctx context.Context, key, company string, data []byte, source string) (*db.CompanyLogo, error)
	// Hints are the company's latest book with a PDF and its offers' links and recruiter addresses.
	Hints(ctx context.Context, key string) (*db.LogoHints, error)
}

type logoAutoRepository struct {
	store *Store
}

func NewLogoAutoRepository(store *Store) LogoAutoRepository {
	return &logoAutoRepository{store: store}
}

func (r *logoAutoRepository) Enqueue(ctx context.Context, companies map[string]string) error {
	if len(companies) == 0 {
		return nil
	}
	keys, names := make([]string, 0, len(companies)), make([]string, 0, len(companies))
	for k, n := range companies {
		keys, names = append(keys, k), append(names, n)
	}
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx, `
		INSERT INTO logo_attempts (company_key, company, next_try_at)
		SELECT t.k, t.c, now() FROM unnest($1::text[], $2::text[]) AS t(k, c)
		WHERE NOT EXISTS (SELECT 1 FROM company_logos l WHERE l.company_key = t.k)
		ON CONFLICT (company_key) DO NOTHING`, keys, names)
	return MapError(err)
}

func (r *logoAutoRepository) Due(ctx context.Context, now time.Time, limit int) ([]db.LogoAttempt, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `
		SELECT a.company_key, a.company, a.tries FROM logo_attempts a
		WHERE a.next_try_at <= $1 AND NOT EXISTS (SELECT 1 FROM company_logos l WHERE l.company_key = a.company_key)
		ORDER BY a.next_try_at, a.company_key LIMIT $2`, now, limit)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[db.LogoAttempt])
	return out, MapError(err)
}

func (r *logoAutoRepository) Tries(ctx context.Context, key string) (int, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var n int
	err := r.store.Conn(ctx).QueryRow(ctx, `SELECT tries FROM logo_attempts WHERE company_key = $1`, key).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return n, MapError(err)
}

func (r *logoAutoRepository) Missed(ctx context.Context, key, company string, tries int, next time.Time, lastSource string) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var last any
	if lastSource != "" {
		last = lastSource
	}
	_, err := r.store.Conn(ctx).Exec(ctx, `
		INSERT INTO logo_attempts (company_key, company, tries, next_try_at, last_source) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (company_key) DO UPDATE SET company = EXCLUDED.company, tries = EXCLUDED.tries,
			next_try_at = EXCLUDED.next_try_at, last_source = EXCLUDED.last_source, updated_at = now()`,
		key, company, tries, next, last)
	return MapError(err)
}

func (r *logoAutoRepository) Done(ctx context.Context, key string) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx, `DELETE FROM logo_attempts WHERE company_key = $1`, key)
	return MapError(err)
}

func (r *logoAutoRepository) Source(ctx context.Context, key string) (string, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var s string
	err := r.store.Conn(ctx).QueryRow(ctx, `SELECT source FROM company_logos WHERE company_key = $1`, key).Scan(&s)
	return s, MapError(err)
}

func (r *logoAutoRepository) SetAuto(ctx context.Context, key, company string, data []byte, source string) (*db.CompanyLogo, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `
		INSERT INTO company_logos (company_key, company, data, source) VALUES ($1, $2, $3, $4)
		ON CONFLICT (company_key) DO UPDATE SET company = EXCLUDED.company, data = EXCLUDED.data, source = EXCLUDED.source,
			updated_by = NULL, updated_at = now()
		WHERE company_logos.source <> 'admin'
		RETURNING company_key, company, updated_at`, key, company, data, source)
	if err != nil {
		return nil, MapError(err)
	}
	l, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.CompanyLogo])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrConflict
	}
	return l, MapError(err)
}

func (r *logoAutoRepository) Hints(ctx context.Context, key string) (*db.LogoHints, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	out := &db.LogoHints{}
	err := r.store.Conn(ctx).QueryRow(ctx, `
		SELECT b.id::text FROM pfe_books b JOIN pfe_book_files f ON f.book_id = b.id
		WHERE `+fmt.Sprintf(sameCompany, "b.company")+` ORDER BY f.created_at DESC LIMIT 1`, key).Scan(&out.BookID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, MapError(err)
	}
	rows, err := r.store.Conn(ctx).Query(ctx, `
		SELECT source_url, coalesce(apply_email, '') FROM jobs
		WHERE `+fmt.Sprintf(sameCompany, "company")+` ORDER BY created_at DESC LIMIT 20`, key)
	if err != nil {
		return nil, MapError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var link, email string
		if err := rows.Scan(&link, &email); err != nil {
			return nil, MapError(err)
		}
		out.Links = append(out.Links, link)
		if email != "" {
			out.Emails = append(out.Emails, email)
		}
	}
	return out, MapError(rows.Err())
}
