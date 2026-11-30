-- +goose Up
-- An archived book is taken away from students without losing anything: its published topics become 'archived'
-- and come back published when the book is restored.
ALTER TABLE pfe_books DROP CONSTRAINT pfe_books_status_check,
  ADD CONSTRAINT pfe_books_status_check CHECK (status IN ('importing', 'draft', 'failed', 'published', 'archived'));
ALTER TABLE jobs DROP CONSTRAINT jobs_review_status_check,
  ADD CONSTRAINT jobs_review_status_check CHECK (review_status IN ('pending', 'published', 'hidden', 'archived'));

-- +goose Down
UPDATE jobs SET review_status = 'published' WHERE review_status = 'archived';
UPDATE pfe_books SET status = 'published' WHERE status = 'archived';
ALTER TABLE jobs DROP CONSTRAINT jobs_review_status_check,
  ADD CONSTRAINT jobs_review_status_check CHECK (review_status IN ('pending', 'published', 'hidden'));
ALTER TABLE pfe_books DROP CONSTRAINT pfe_books_status_check,
  ADD CONSTRAINT pfe_books_status_check CHECK (status IN ('importing', 'draft', 'failed', 'published'));
