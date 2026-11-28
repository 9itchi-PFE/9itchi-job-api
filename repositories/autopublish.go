package repositories

import (
	"context"
	"errors"
	"time"

	"9itchi-job-api/models/db"

	"github.com/jackc/pgx/v5"
)

// autoPublishLock is the PostgreSQL advisory lock key of the backlog run: one run at a time over every instance.
const autoPublishLock int64 = 0x39697463685f6170 // "9itch_ap"

// AutoPublishRepository holds what the automatic publishing reads and writes besides books.Publish and jobs.SetReview.
type AutoPublishRepository interface {
	// TryLock takes the backlog run's lock on one connection kept aside; ok is false when another instance holds it.
	// unlock gives it back (closing the connection if that fails, which frees it too).
	TryLock(ctx context.Context) (unlock func(), ok bool, err error)
	// PendingTopics returns the pending topics of a book, whole, in the book's order.
	PendingTopics(ctx context.Context, bookID string, limit int) ([]*db.Job, error)
	// DraftBooks returns the books read and never published, oldest first.
	DraftBooks(ctx context.Context, limit int) ([]string, error)
	// PublishedWithPending returns the published books that still have pending topics, oldest first.
	PublishedWithPending(ctx context.Context, limit int) ([]string, error)
	// FailedBooks returns the failed books never read again automatically, oldest first.
	FailedBooks(ctx context.Context, limit int) ([]string, error)
	// MarkRetried records that the automatic reading of a failed book started (or can never start); false when it
	// already was: a book is read again automatically once.
	MarkRetried(ctx context.Context, bookID string) (bool, error)
	// PendingOffers returns pending offers that are not book topics (site, board, link) and still open on day openOn,
	// oldest first.
	PendingOffers(ctx context.Context, limit int, openOn time.Time) ([]*db.Job, error)
	// PublishBook publishes, with no reviewer, the topics named that are still pending (one an admin hid or published
	// meanwhile is skipped) and, when at least one was, the book (a published book keeps its day). It returns how
	// many topics it published.
	PublishBook(ctx context.Context, bookID string, jobIDs []string, day time.Time) (int, error)
	// PublishPending publishes, with no reviewer, an offer still pending; false when it no longer is.
	PublishPending(ctx context.Context, jobID string) (bool, error)
	// CountPendingTopics counts the pending topics of every book.
	CountPendingTopics(ctx context.Context) (int, error)
	// Fill sets the fields of f on a pending offer only where the offer has none: a value it has is never replaced.
	Fill(ctx context.Context, jobID string, f db.JobFill) error
	// SetNote records why a pending offer stays pending.
	SetNote(ctx context.Context, jobID, note string) error
}

type autoPublishRepository struct {
	store *Store
}

func NewAutoPublishRepository(store *Store) AutoPublishRepository {
	return &autoPublishRepository{store: store}
}

func (r *autoPublishRepository) TryLock(ctx context.Context) (func(), bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	conn, err := r.store.pool.Acquire(ctx)
	if err != nil {
		return nil, false, MapError(err)
	}
	var ok bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, autoPublishLock).Scan(&ok); err != nil {
		conn.Release()
		return nil, false, MapError(err)
	}
	if !ok {
		conn.Release()
		return nil, false, nil
	}
	unlock := func() {
		ctx, cancel := context.WithTimeout(context.Background(), queryTimeout)
		defer cancel()
		if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, autoPublishLock); err != nil {
			// A session lock lives as long as its connection: closing it frees the lock.
			_ = conn.Hijack().Close(ctx)
			return
		}
		conn.Release()
	}
	return unlock, true, nil
}

func (r *autoPublishRepository) jobs(ctx context.Context, sql string, args ...any) ([]*db.Job, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[db.Job])
	return out, MapError(err)
}

func (r *autoPublishRepository) ids(ctx context.Context, sql string, args ...any) ([]string, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, sql, args...)
	if err != nil {
		return nil, MapError(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return out, MapError(err)
}

func (r *autoPublishRepository) PendingTopics(ctx context.Context, bookID string, limit int) ([]*db.Job, error) {
	return r.jobs(ctx, `SELECT `+jobColumns+` FROM jobs WHERE book_id = $1 AND review_status = 'pending'
ORDER BY pdf_page NULLS LAST, ref NULLS LAST, title, id LIMIT $2`, bookID, limit)
}

func (r *autoPublishRepository) DraftBooks(ctx context.Context, limit int) ([]string, error) {
	return r.ids(ctx, `SELECT id::text FROM pfe_books WHERE status = 'draft' ORDER BY created_at, id LIMIT $1`, limit)
}

func (r *autoPublishRepository) PublishedWithPending(ctx context.Context, limit int) ([]string, error) {
	return r.ids(ctx, `
SELECT b.id::text FROM pfe_books b
WHERE b.status = 'published' AND EXISTS (SELECT 1 FROM jobs j WHERE j.book_id = b.id AND j.review_status = 'pending')
ORDER BY b.created_at, b.id LIMIT $1`, limit)
}

func (r *autoPublishRepository) FailedBooks(ctx context.Context, limit int) ([]string, error) {
	return r.ids(ctx, `SELECT id::text FROM pfe_books WHERE status = 'failed' AND auto_retried_at IS NULL ORDER BY created_at, id LIMIT $1`, limit)
}

func (r *autoPublishRepository) MarkRetried(ctx context.Context, bookID string) (bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	tag, err := r.store.Conn(ctx).Exec(ctx, `UPDATE pfe_books SET auto_retried_at = now() WHERE id = $1 AND auto_retried_at IS NULL`, bookID)
	if err != nil {
		return false, MapError(err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *autoPublishRepository) PendingOffers(ctx context.Context, limit int, openOn time.Time) ([]*db.Job, error) {
	return r.jobs(ctx, `SELECT `+jobColumns+` FROM jobs
WHERE review_status = 'pending' AND book_id IS NULL AND origin IN ('site', 'board', 'link')
  AND (closes_on IS NULL OR closes_on >= $2::date)
ORDER BY created_at, id LIMIT $1`, limit, openOn)
}

func (r *autoPublishRepository) PublishBook(ctx context.Context, bookID string, jobIDs []string, day time.Time) (int, error) {
	n := 0
	err := r.store.WithTx(ctx, func(ctx context.Context) error {
		ctx, cancel := QueryTimeout(ctx)
		defer cancel()
		tag, err := r.store.Conn(ctx).Exec(ctx, `
UPDATE jobs SET review_status = 'published', reviewed_at = now(), reviewed_by = NULL, review_note = NULL, updated_at = now()
WHERE book_id = $1 AND id = ANY($2::uuid[]) AND review_status = 'pending'`, bookID, jobIDs)
		if err != nil {
			return MapError(err)
		}
		if n = int(tag.RowsAffected()); n == 0 {
			return nil
		}
		tag, err = r.store.Conn(ctx).Exec(ctx, `
UPDATE pfe_books SET published_on = CASE WHEN status = 'published' THEN published_on ELSE $2::date END,
  status = 'published', import_error = '', updated_at = now()
WHERE id = $1 AND status IN ('draft', 'published')`, bookID, day)
		if err != nil {
			return MapError(err)
		}
		if tag.RowsAffected() == 0 {
			// The book is being read again or was deleted meanwhile: nothing is published.
			n = 0
			return ErrConflict
		}
		return nil
	})
	if errors.Is(err, ErrConflict) {
		return 0, nil
	}
	return n, err
}

func (r *autoPublishRepository) PublishPending(ctx context.Context, jobID string) (bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	tag, err := r.store.Conn(ctx).Exec(ctx, `
UPDATE jobs SET review_status = 'published', reviewed_at = now(), reviewed_by = NULL, review_note = NULL, updated_at = now()
WHERE id = $1 AND review_status = 'pending'`, jobID)
	if err != nil {
		return false, MapError(err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *autoPublishRepository) CountPendingTopics(ctx context.Context) (int, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var n int
	err := r.store.Conn(ctx).QueryRow(ctx, `SELECT count(*) FROM jobs WHERE book_id IS NOT NULL AND review_status = 'pending'`).Scan(&n)
	return n, MapError(err)
}

func (r *autoPublishRepository) Fill(ctx context.Context, jobID string, f db.JobFill) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx, `
UPDATE jobs SET
  location = CASE WHEN btrim(location) = '' THEN COALESCE(NULLIF(btrim($2), ''), location) ELSE location END,
  starts_on = COALESCE(starts_on, $3), duration_months = COALESCE(duration_months, $4),
  work_mode = COALESCE(work_mode, NULLIF($5, '')),
  skills = CASE WHEN cardinality(skills) = 0 THEN COALESCE($6::text[], skills) ELSE skills END,
  updated_at = now()
WHERE id = $1 AND review_status = 'pending'`, jobID, f.Location, f.StartsOn, f.DurationMonths, f.WorkMode, f.Skills)
	return MapError(err)
}

func (r *autoPublishRepository) SetNote(ctx context.Context, jobID, note string) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx, `UPDATE jobs SET review_note = NULLIF($2, '') WHERE id = $1 AND review_status = 'pending'`, jobID, note)
	return MapError(err)
}
