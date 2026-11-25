-- +goose Up
-- A PFE book an admin imports from a PDF: it is read in the background (importing), waits for the admin's check
-- (draft) and is shown to students once published. Books stored before this migration were already shown.
ALTER TABLE pfe_books
  ADD COLUMN status text NOT NULL DEFAULT 'published' CHECK (status IN ('importing', 'draft', 'failed', 'published')),
  ADD COLUMN import_error text NOT NULL DEFAULT '' CHECK (length(import_error) <= 60),
  ADD COLUMN imported_by uuid;
CREATE INDEX pfe_books_status_idx ON pfe_books (status) WHERE status <> 'published';

-- The PDF itself, kept apart from the book so that no list ever reads it.
CREATE TABLE pfe_book_files (
  book_id uuid PRIMARY KEY REFERENCES pfe_books (id) ON DELETE CASCADE,
  filename text NOT NULL CHECK (length(filename) BETWEEN 1 AND 200),
  size integer NOT NULL CHECK (size BETWEEN 1 AND 20971520),
  data bytea NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX jobs_book_review_idx ON jobs (book_id, review_status) WHERE book_id IS NOT NULL;

-- +goose Down
DROP INDEX jobs_book_review_idx;
DROP TABLE pfe_book_files;
DROP INDEX pfe_books_status_idx;
-- Books that were never published were never shown: they go with their status.
DELETE FROM jobs WHERE book_id IN (SELECT id FROM pfe_books WHERE status <> 'published') AND review_status <> 'published';
DELETE FROM pfe_books WHERE status <> 'published';
ALTER TABLE pfe_books DROP COLUMN imported_by, DROP COLUMN import_error, DROP COLUMN status;
