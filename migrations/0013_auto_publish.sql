-- +goose Up
-- Why an offer or a book topic stays pending after the automatic publishing (« description trop courte »); cleared
-- when it is published.
ALTER TABLE jobs ADD COLUMN review_note text;

-- When the backlog run read a failed book again by itself: it does so once only.
ALTER TABLE pfe_books ADD COLUMN auto_retried_at timestamptz;

-- +goose Down
ALTER TABLE pfe_books DROP COLUMN auto_retried_at;
ALTER TABLE jobs DROP COLUMN review_note;
