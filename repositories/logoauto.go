package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"9itchi-job-api/models/db"

	"github.com/jackc/pgx/v5"
)

// sameCompany matches a column to a company key the way services.CompanyKey builds it (lower case, spaces
// collapsed). Go folds every Unicode space and PostgreSQL only \s: a name with a rare space (U+00A0) may miss its
// hints. Migration 0012 indexes this expression on jobs and pfe_books.
const sameCompany = `lower(regexp_replace(btrim(%s), '\s+', ' ', 'g')) = $1`

// LogoAutoRepository keeps the logos found automatically and the companies whose logo is still to find.
type LogoAutoRepository interface {
	// Enqueue queues companies (key -> name) that have no logo, to try now; one already queued keeps its turn.
	Enqueue(ctx context.Context, companies map[string]string) error
	// Claim takes up to limit queued companies whose turn has come and that still have no logo, oldest turn first,
	// and moves their turn hold later, so that two batches never take the same company (SKIP LOCKED).
	Claim(ctx context.Context, limit int, hold time.Duration) ([]db.LogoAttempt, error)
	// Missed records a missed search in one statement: tries + 1, next turn in 1 day, 7 days, then every 30 days.
	Missed(ctx context.Context, key, company, lastSource string) error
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

func (r *logoAutoRepository) Claim(ctx context.Context, limit int, hold time.Duration) ([]db.LogoAttempt, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `
		WITH due AS (
			SELECT a.company_key FROM logo_attempts a
			WHERE a.next_try_at <= now() AND NOT EXISTS (SELECT 1 FROM company_logos l WHERE l.company_key = a.company_key)
			ORDER BY a.next_try_at, a.company_key LIMIT $1
			FOR UPDATE SKIP LOCKED)
		UPDATE logo_attempts a SET next_try_at = now() + $2 * interval '1 second', updated_at = now()
		FROM due WHERE a.company_key = due.company_key
		RETURNING a.company_key, a.company, a.tries`, limit, hold.Seconds())
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[db.LogoAttempt])
	return out, MapError(err)
}

func (r *logoAutoRepository) Missed(ctx context.Context, key, company, lastSource string) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var last any
	if lastSource != "" {
		last = lastSource
	}
	_, err := r.store.Conn(ctx).Exec(ctx, `
		INSERT INTO logo_attempts (company_key, company, tries, next_try_at, last_source)
		VALUES ($1, $2, 1, now() + interval '1 day', $3)
		ON CONFLICT (company_key) DO UPDATE SET company = EXCLUDED.company, tries = logo_attempts.tries + 1,
			next_try_at = now() + CASE logo_attempts.tries + 1 WHEN 1 THEN interval '1 day' WHEN 2 THEN interval '7 days'
				ELSE interval '30 days' END,
			last_source = EXCLUDED.last_source, updated_at = now()`, key, company, last)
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
