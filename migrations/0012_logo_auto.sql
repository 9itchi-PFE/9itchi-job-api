-- +goose Up
-- Logos found automatically: source says where a logo comes from ('admin' upload, else 'book_cover', 'site' or
-- 'icon_service'). An admin logo is never replaced by a found one; an admin upload replaces a found one.
ALTER TABLE company_logos
  ADD COLUMN source text NOT NULL DEFAULT 'admin' CHECK (source IN ('admin', 'book_cover', 'site', 'icon_service'));

-- Companies whose logo is still to find: queued when their offers or book come in (next_try_at = now), tried again
-- 1 day, 7 days, then every 30 days after each miss (tries). A company that has a logo is skipped.
CREATE TABLE logo_attempts (
  company_key text PRIMARY KEY CHECK (length(company_key) BETWEEN 1 AND 200),
  company text NOT NULL CHECK (length(company) BETWEEN 1 AND 200),
  tries int NOT NULL DEFAULT 0 CHECK (tries >= 0),
  next_try_at timestamptz NOT NULL,
  last_source text,
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX logo_attempts_next_try_at_idx ON logo_attempts (next_try_at);

-- A company's offers and books, found by its key (repositories/logoauto.go Hints).
CREATE INDEX jobs_company_key_idx ON jobs ((lower(regexp_replace(btrim(company), '\s+', ' ', 'g'))));
CREATE INDEX pfe_books_company_key_idx ON pfe_books ((lower(regexp_replace(btrim(company), '\s+', ' ', 'g'))));

-- +goose Down
DROP INDEX pfe_books_company_key_idx;
DROP INDEX jobs_company_key_idx;
DROP TABLE logo_attempts;
ALTER TABLE company_logos DROP COLUMN source;
