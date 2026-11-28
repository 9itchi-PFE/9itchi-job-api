package repositories

import (
	"context"

	"9itchi-job-api/models/db"

	"github.com/jackc/pgx/v5"
)

// LogoRepository keeps one logo per company.
type LogoRepository interface {
	// List is every company that has a logo, without the images.
	List(ctx context.Context) ([]db.CompanyLogo, error)
	// Get is the image of one company's logo (ErrNotFound when it has none).
	Get(ctx context.Context, key string) ([]byte, error)
	// Set stores or replaces a company's logo.
	Set(ctx context.Context, key, company string, data []byte, by string) (*db.CompanyLogo, error)
	// Delete removes a company's logo (none: nothing happens).
	Delete(ctx context.Context, key string) error
}

type logoRepository struct {
	store *Store
}

func NewLogoRepository(store *Store) LogoRepository {
	return &logoRepository{store: store}
}

func (r *logoRepository) List(ctx context.Context) ([]db.CompanyLogo, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT company_key, company, updated_at FROM company_logos ORDER BY company_key`)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByName[db.CompanyLogo])
	return out, MapError(err)
}

func (r *logoRepository) Get(ctx context.Context, key string) ([]byte, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var data []byte
	err := r.store.Conn(ctx).QueryRow(ctx, `SELECT data FROM company_logos WHERE company_key = $1`, key).Scan(&data)
	return data, MapError(err)
}

func (r *logoRepository) Set(ctx context.Context, key, company string, data []byte, by string) (*db.CompanyLogo, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var updatedBy any
	if by != "" {
		updatedBy = by
	}
	// An uploaded logo ends any search for one.
	rows, err := r.store.Conn(ctx).Query(ctx, `
		WITH searched AS (DELETE FROM logo_attempts WHERE company_key = $1)
		INSERT INTO company_logos (company_key, company, data, updated_by) VALUES ($1, $2, $3, $4)
		ON CONFLICT (company_key) DO UPDATE SET company = EXCLUDED.company, data = EXCLUDED.data,
			updated_by = EXCLUDED.updated_by, source = 'admin', updated_at = now()
		RETURNING company_key, company, updated_at`, key, company, data, updatedBy)
	if err != nil {
		return nil, MapError(err)
	}
	l, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.CompanyLogo])
	return l, MapError(err)
}

func (r *logoRepository) Delete(ctx context.Context, key string) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx, `DELETE FROM company_logos WHERE company_key = $1`, key)
	return MapError(err)
}
