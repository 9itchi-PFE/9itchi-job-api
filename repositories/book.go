package repositories

import (
	"context"
	"time"

	"9itchi-job-api/models/db"

	"github.com/jackc/pgx/v5"
)

// BookRepository stores PFE books. Their topics are rows of jobs (jobs.book_id).
type BookRepository interface {
	Create(ctx context.Context, b *db.Book) (*db.Book, error)
	GetByID(ctx context.Context, id string) (*db.Book, error)
	// List returns one page of books, newest first, with their open topic count on day openOn, plus the total.
	List(ctx context.Context, openOn time.Time, limit, offset int) ([]*db.BookSummary, int, error)
	// Existing returns which of ids are books.
	Existing(ctx context.Context, ids []string) (map[string]bool, error)
}

type bookRepository struct {
	store *Store
}

func NewBookRepository(store *Store) BookRepository {
	return &bookRepository{store: store}
}

const bookColumns = `id, company, sector, city, title, summary, year, published_on, pdf_url, pages, created_at, updated_at`

func (r *bookRepository) Create(ctx context.Context, b *db.Book) (*db.Book, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `
INSERT INTO pfe_books (company, sector, city, title, summary, year, published_on, pdf_url, pages)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING `+bookColumns,
		b.Company, b.Sector, b.City, b.Title, b.Summary, b.Year, b.PublishedOn, b.PdfURL, b.Pages)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.Book])
	return out, MapError(err)
}

func (r *bookRepository) GetByID(ctx context.Context, id string) (*db.Book, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT `+bookColumns+` FROM pfe_books WHERE id = $1`, id)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.Book])
	return out, MapError(err)
}

func (r *bookRepository) List(ctx context.Context, openOn time.Time, limit, offset int) ([]*db.BookSummary, int, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var total int
	if err := r.store.Conn(ctx).QueryRow(ctx, `SELECT count(*) FROM pfe_books`).Scan(&total); err != nil {
		return nil, 0, MapError(err)
	}
	rows, err := r.store.Conn(ctx).Query(ctx, `
SELECT b.id, b.company, b.sector, b.city, b.title, b.summary, b.year, b.published_on, b.pdf_url, b.pages, b.created_at, b.updated_at,
  (SELECT count(*) FROM jobs j WHERE j.book_id = b.id AND j.review_status = 'published'
    AND (j.closes_on IS NULL OR j.closes_on >= $1::date))::int AS open_jobs
FROM pfe_books b
ORDER BY b.published_on DESC, b.id
LIMIT $2 OFFSET $3`, openOn, limit, offset)
	if err != nil {
		return nil, 0, MapError(err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[db.BookSummary])
	if err != nil {
		return nil, 0, MapError(err)
	}
	return items, total, nil
}

func (r *bookRepository) Existing(ctx context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT id::text FROM pfe_books WHERE id = ANY($1::uuid[])`, ids)
	if err != nil {
		return nil, MapError(err)
	}
	ids, err = pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, MapError(err)
	}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}
