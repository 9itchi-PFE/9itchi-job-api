package repositories

import (
	"context"
	"errors"
	"time"

	"9itchi-job-api/models/db"

	"github.com/jackc/pgx/v5"
)

// BookRepository stores PFE books. Their topics are rows of jobs (jobs.book_id).
type BookRepository interface {
	// Create inserts a book; an empty Status is a published book.
	Create(ctx context.Context, b *db.Book) (*db.Book, error)
	// GetByID returns a book in any state.
	GetByID(ctx context.Context, id string) (*db.Book, error)
	// List returns one page of published books, newest first, with their open topic count on day openOn, plus the total.
	List(ctx context.Context, openOn time.Time, limit, offset int) ([]*db.BookSummary, int, error)
	// Existing returns which of ids are books.
	Existing(ctx context.Context, ids []string) (map[string]bool, error)

	// AdminList returns one page of the books in status (every status when ""), newest first, with its file's name
	// and how its topics stand, plus how many books match. Never the PDF.
	AdminList(ctx context.Context, status, search string, limit, offset int) ([]*db.AdminBook, int, error)
	// AdminCounts counts the books in each status.
	AdminCounts(ctx context.Context) (map[string]int, error)
	// AdminGet is one row of AdminList (ErrNotFound if unknown).
	AdminGet(ctx context.Context, id string) (*db.AdminBook, error)
	// Topics returns the topics of a book in every review state, in the book's order.
	Topics(ctx context.Context, bookID string, limit int) ([]*db.BookTopic, error)
	// CreateImported inserts a book and its PDF together (f.BookID is filled).
	CreateImported(ctx context.Context, b *db.Book, f *db.BookFile) (*db.Book, error)
	// HasFile says whether the PDF of a book is kept, without reading it.
	HasFile(ctx context.Context, bookID string) (bool, error)
	// GetFile returns the PDF of a book (ErrNotFound if it has none).
	GetFile(ctx context.Context, bookID string) (*db.BookFile, error)
	// SetMeta fills what the reading of the PDF found about the book; an empty value keeps what is stored.
	SetMeta(ctx context.Context, id string, b *db.Book) error
	// Touch marks the moment a waiting book's reading really starts, so « Réessayer » counts its stuck time from there.
	Touch(ctx context.Context, id string) error
	// Finish ends a reading: the book becomes status with errCode. Only a book still being read changes.
	Finish(ctx context.Context, id, status, errCode string) error
	// ClaimRetry puts back to "importing" a book whose reading failed, or has been going on since before stuckBefore
	// (the instance reading it died). claimed is false when the book is in another state.
	ClaimRetry(ctx context.Context, id string, stuckBefore time.Time) (claimed bool, err error)
	// Edit changes the book and applies e.Common, and the company, to its topics that are not published yet.
	Edit(ctx context.Context, id string, e db.BookEdit) error
	// Publish shows the book and the topics named to students. ok is false, and nothing changes, when a topic named
	// is not a topic of this book. A book still being read, or whose reading failed, is ErrConflict.
	Publish(ctx context.Context, id string, jobIDs []string, by string, day time.Time) (ok bool, err error)
	// Delete removes a book in any state, its PDF and all its topics, published ones included (saved jobs go with
	// them).
	Delete(ctx context.Context, id string) error
	// Archive takes a published book away from students: the book and its published topics become archived. A book
	// in another state is ErrConflict.
	Archive(ctx context.Context, id string) error
	// Unarchive publishes an archived book again, with the topics it had published. Another state is ErrConflict.
	Unarchive(ctx context.Context, id string) error
	// ImportHealth counts the books whose reading failed since failedSince, and those still being read since before
	// stuckBefore (for the watch).
	ImportHealth(ctx context.Context, failedSince, stuckBefore time.Time) (failed, stuck int, err error)
}

type bookRepository struct {
	store *Store
}

func NewBookRepository(store *Store) BookRepository {
	return &bookRepository{store: store}
}

func (r *bookRepository) ImportHealth(ctx context.Context, failedSince, stuckBefore time.Time) (failed, stuck int, err error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	err = r.store.Conn(ctx).QueryRow(ctx, `
SELECT count(*) FILTER (WHERE status = 'failed' AND updated_at >= $1),
       count(*) FILTER (WHERE status = 'importing' AND updated_at < $2)
FROM pfe_books`, failedSince, stuckBefore).Scan(&failed, &stuck)
	return failed, stuck, MapError(err)
}

const bookColumns = `id, company, sector, city, title, summary, year, published_on, pdf_url, pages, status, import_error, imported_by, created_at, updated_at`

func (r *bookRepository) Create(ctx context.Context, b *db.Book) (*db.Book, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `
INSERT INTO pfe_books (company, sector, city, title, summary, year, published_on, pdf_url, pages, status, imported_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, COALESCE(NULLIF($10, ''), 'published'), $11)
RETURNING `+bookColumns,
		b.Company, b.Sector, b.City, b.Title, b.Summary, b.Year, b.PublishedOn, b.PdfURL, b.Pages, b.Status, b.ImportedBy)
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
	if err := r.store.Conn(ctx).QueryRow(ctx, `SELECT count(*) FROM pfe_books WHERE status = 'published'`).Scan(&total); err != nil {
		return nil, 0, MapError(err)
	}
	rows, err := r.store.Conn(ctx).Query(ctx, `
SELECT `+prefixed("b", bookColumns)+`,
  (SELECT count(*) FROM jobs j WHERE j.book_id = b.id AND j.review_status = 'published'
    AND (j.closes_on IS NULL OR j.closes_on >= $1::date))::int AS open_jobs
FROM pfe_books b
WHERE b.status = 'published'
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

// prefixed writes a column list with a table alias: "id, title" becomes "b.id, b.title".
func prefixed(alias, columns string) string {
	out := ""
	start := 0
	for i := 0; i <= len(columns); i++ {
		if i == len(columns) || columns[i] == ',' {
			col := columns[start:i]
			for len(col) > 0 && col[0] == ' ' {
				col = col[1:]
			}
			if out != "" {
				out += ", "
			}
			out += alias + "." + col
			start = i + 1
		}
	}
	return out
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

// adminBooks is the query of the admin's rows, never with pfe_book_files.data.
func adminBooks(tail string) string {
	return `SELECT ` + prefixed("b", bookColumns) + `, f.filename, f.size AS file_size,
  (SELECT count(*) FROM jobs j WHERE j.book_id = b.id AND j.review_status = 'pending')::int AS pending,
  (SELECT count(*) FROM jobs j WHERE j.book_id = b.id AND j.review_status = 'published')::int AS published,
  (SELECT count(*) FROM jobs j WHERE j.book_id = b.id AND j.review_status = 'hidden')::int AS hidden,
  (SELECT count(*) FROM jobs j WHERE j.book_id = b.id AND j.review_status = 'archived')::int AS archived
FROM pfe_books b LEFT JOIN pfe_book_files f ON f.book_id = b.id` + tail
}

func (r *bookRepository) AdminList(ctx context.Context, status, search string, limit, offset int) ([]*db.AdminBook, int, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	// search: company, title or file name containing it, case and accents aside ("" = every book).
	like := folded("'%' || $2 || '%'")
	where := ` WHERE ($1 = '' OR b.status = $1) AND ($2 = '' OR ` + folded("b.company") + ` LIKE ` + like + ` OR ` + folded("b.title") +
		` LIKE ` + like + ` OR ` + folded("coalesce(f.filename, '')") + ` LIKE ` + like + `)`
	term := likeEscaper.Replace(search)
	var total int
	if err := r.store.Conn(ctx).QueryRow(ctx, `SELECT count(*) FROM pfe_books b LEFT JOIN pfe_book_files f ON f.book_id = b.id`+where,
		status, term).Scan(&total); err != nil {
		return nil, 0, MapError(err)
	}
	rows, err := r.store.Conn(ctx).Query(ctx, adminBooks(where+` ORDER BY b.created_at DESC, b.id LIMIT $3 OFFSET $4`),
		status, term, limit, offset)
	if err != nil {
		return nil, 0, MapError(err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[db.AdminBook])
	return items, total, MapError(err)
}

func (r *bookRepository) AdminCounts(ctx context.Context) (map[string]int, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT status, count(*)::int FROM pfe_books GROUP BY status`)
	if err != nil {
		return nil, MapError(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, MapError(err)
		}
		out[s] = n
	}
	return out, MapError(rows.Err())
}

func (r *bookRepository) AdminGet(ctx context.Context, id string) (*db.AdminBook, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, adminBooks(` WHERE b.id = $1`), id)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.AdminBook])
	return out, MapError(err)
}

func (r *bookRepository) Topics(ctx context.Context, bookID string, limit int) ([]*db.BookTopic, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `
SELECT id, ref, title, topic, skills, pdf_page, review_status, closes_on, char_length(description)::int AS subject_len,
  location, starts_on, duration_months, stipend_tnd, work_mode, review_note
FROM jobs WHERE book_id = $1
ORDER BY pdf_page NULLS LAST, ref NULLS LAST, title, id
LIMIT $2`, bookID, limit)
	if err != nil {
		return nil, MapError(err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[db.BookTopic])
	return items, MapError(err)
}

func (r *bookRepository) CreateImported(ctx context.Context, b *db.Book, f *db.BookFile) (*db.Book, error) {
	var out *db.Book
	err := r.store.WithTx(ctx, func(ctx context.Context) error {
		var err error
		if out, err = r.Create(ctx, b); err != nil {
			return err
		}
		ctx, cancel := QueryTimeout(ctx)
		defer cancel()
		f.BookID = out.ID
		_, err = r.store.Conn(ctx).Exec(ctx, `INSERT INTO pfe_book_files (book_id, filename, size, data) VALUES ($1, $2, $3, $4)`,
			f.BookID, f.Filename, f.Size, f.Data)
		return MapError(err)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (r *bookRepository) HasFile(ctx context.Context, bookID string) (bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var has bool
	err := r.store.Conn(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pfe_book_files WHERE book_id = $1)`, bookID).Scan(&has)
	return has, MapError(err)
}

func (r *bookRepository) GetFile(ctx context.Context, bookID string) (*db.BookFile, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT book_id, filename, size, data FROM pfe_book_files WHERE book_id = $1`, bookID)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.BookFile])
	return out, MapError(err)
}

func (r *bookRepository) SetMeta(ctx context.Context, id string, b *db.Book) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx, `
UPDATE pfe_books SET
  company = COALESCE(NULLIF($2, ''), company), sector = COALESCE($3, sector), city = COALESCE($4, city),
  title = COALESCE(NULLIF($5, ''), title), summary = COALESCE(NULLIF($6, ''), summary),
  year = COALESCE(NULLIF($7, 0), year), updated_at = now()
WHERE id = $1`, id, b.Company, b.Sector, b.City, b.Title, b.Summary, b.Year)
	return MapError(err)
}

func (r *bookRepository) Finish(ctx context.Context, id, status, errCode string) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx,
		`UPDATE pfe_books SET status = $2, import_error = $3, updated_at = now() WHERE id = $1 AND status = 'importing'`, id, status, errCode)
	return MapError(err)
}

func (r *bookRepository) Touch(ctx context.Context, id string) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx, `UPDATE pfe_books SET updated_at = now() WHERE id = $1 AND status = 'importing'`, id)
	return MapError(err)
}

func (r *bookRepository) ClaimRetry(ctx context.Context, id string, stuckBefore time.Time) (bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	tag, err := r.store.Conn(ctx).Exec(ctx, `
UPDATE pfe_books SET status = 'importing', import_error = '', updated_at = now()
WHERE id = $1 AND (status = 'failed' OR (status = 'importing' AND updated_at < $2))`, id, stuckBefore)
	if err != nil {
		return false, MapError(err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *bookRepository) Edit(ctx context.Context, id string, e db.BookEdit) error {
	return r.store.WithTx(ctx, func(ctx context.Context) error {
		ctx, cancel := QueryTimeout(ctx)
		defer cancel()
		tag, err := r.store.Conn(ctx).Exec(ctx, `
UPDATE pfe_books SET company = $2, sector = $3, city = $4, title = $5, summary = $6, year = $7, updated_at = now() WHERE id = $1`,
			id, e.Company, e.Sector, e.City, e.Title, e.Summary, e.Year)
		if err != nil {
			return MapError(err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		c := e.Common
		_, err = r.store.Conn(ctx).Exec(ctx, `
UPDATE jobs SET company = $2,
  location = COALESCE(NULLIF($3, ''), location), starts_on = COALESCE($4, starts_on), closes_on = COALESCE($5, closes_on),
  duration_months = COALESCE($6, duration_months), stipend_tnd = COALESCE($7, stipend_tnd),
  work_mode = COALESCE(NULLIF($8, ''), work_mode), updated_at = now()
WHERE book_id = $1 AND review_status <> 'published'`,
			id, e.Company, c.Location, c.StartsOn, c.ClosesOn, c.DurationMonths, c.StipendTND, c.WorkMode)
		return MapError(err)
	})
}

func (r *bookRepository) Publish(ctx context.Context, id string, jobIDs []string, by string, day time.Time) (bool, error) {
	errOther := errors.New("a topic of another book")
	err := r.store.WithTx(ctx, func(ctx context.Context) error {
		ctx, cancel := QueryTimeout(ctx)
		defer cancel()
		// A book already published keeps the day it was first shown.
		tag, err := r.store.Conn(ctx).Exec(ctx, `
UPDATE pfe_books SET published_on = CASE WHEN status = 'published' THEN published_on ELSE $2::date END,
  status = 'published', import_error = '', updated_at = now()
WHERE id = $1 AND status IN ('draft', 'published')`, id, day)
		if err != nil {
			return MapError(err)
		}
		if tag.RowsAffected() == 0 {
			var exists bool
			if err := r.store.Conn(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pfe_books WHERE id = $1)`, id).Scan(&exists); err != nil {
				return MapError(err)
			}
			if !exists {
				return ErrNotFound
			}
			return ErrConflict
		}
		tag, err = r.store.Conn(ctx).Exec(ctx, `
UPDATE jobs SET review_status = 'published', reviewed_at = now(), reviewed_by = $3, review_note = NULL, updated_at = now()
WHERE book_id = $1 AND id = ANY($2::uuid[])`, id, jobIDs, by)
		if err != nil {
			return MapError(err)
		}
		if int(tag.RowsAffected()) != len(jobIDs) {
			return errOther
		}
		return nil
	})
	if errors.Is(err, errOther) {
		return false, nil
	}
	return err == nil, err
}

func (r *bookRepository) Delete(ctx context.Context, id string) error {
	return r.store.WithTx(ctx, func(ctx context.Context) error {
		ctx, cancel := QueryTimeout(ctx)
		defer cancel()
		var status string
		if err := r.store.Conn(ctx).QueryRow(ctx, `SELECT status FROM pfe_books WHERE id = $1 FOR UPDATE`, id).Scan(&status); err != nil {
			return MapError(err)
		}
		if _, err := r.store.Conn(ctx).Exec(ctx, `DELETE FROM jobs WHERE book_id = $1`, id); err != nil {
			return MapError(err)
		}
		_, err := r.store.Conn(ctx).Exec(ctx, `DELETE FROM pfe_books WHERE id = $1`, id)
		return MapError(err)
	})
}

func (r *bookRepository) Archive(ctx context.Context, id string) error {
	return r.moveBook(ctx, id, db.BookPublished, db.BookArchived, db.ReviewPublished, db.ReviewArchived)
}

func (r *bookRepository) Unarchive(ctx context.Context, id string) error {
	return r.moveBook(ctx, id, db.BookArchived, db.BookPublished, db.ReviewArchived, db.ReviewPublished)
}

// moveBook changes a book from status from to status to, and its topics from review state topicsFrom to topicsTo,
// together. ErrNotFound for an unknown book, ErrConflict for a book not in status from.
func (r *bookRepository) moveBook(ctx context.Context, id, from, to, topicsFrom, topicsTo string) error {
	return r.store.WithTx(ctx, func(ctx context.Context) error {
		ctx, cancel := QueryTimeout(ctx)
		defer cancel()
		var status string
		if err := r.store.Conn(ctx).QueryRow(ctx, `SELECT status FROM pfe_books WHERE id = $1 FOR UPDATE`, id).Scan(&status); err != nil {
			return MapError(err)
		}
		if status != from {
			return ErrConflict
		}
		if _, err := r.store.Conn(ctx).Exec(ctx, `UPDATE pfe_books SET status = $2, updated_at = now() WHERE id = $1`, id, to); err != nil {
			return MapError(err)
		}
		_, err := r.store.Conn(ctx).Exec(ctx, `
UPDATE jobs SET review_status = $3, updated_at = now() WHERE book_id = $1 AND review_status = $2`, id, topicsFrom, topicsTo)
		return MapError(err)
	})
}
