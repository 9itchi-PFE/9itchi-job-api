-- +goose Up
-- PFE offer fields shown on the offers screens (study, sprint 1): stipend, duration, work mode,
-- start date, closing date, skills, pair work, PFE book of origin and the email used for 1-click apply.
ALTER TABLE jobs
  ADD COLUMN stipend_tnd integer CHECK (stipend_tnd IS NULL OR stipend_tnd BETWEEN 0 AND 100000),
  ADD COLUMN duration_months smallint CHECK (duration_months IS NULL OR duration_months BETWEEN 1 AND 12),
  ADD COLUMN work_mode text CHECK (work_mode IS NULL OR work_mode IN ('on_site', 'hybrid', 'remote')),
  ADD COLUMN starts_on date,
  ADD COLUMN closes_on date,
  ADD COLUMN skills text[] NOT NULL DEFAULT '{}',
  ADD COLUMN pair_ok boolean NOT NULL DEFAULT false,
  ADD COLUMN book_id uuid,
  ADD COLUMN apply_email text CHECK (apply_email IS NULL OR (length(apply_email) <= 254 AND apply_email LIKE '%_@_%'));

CREATE INDEX jobs_closes_on_idx ON jobs (closes_on) WHERE closes_on IS NOT NULL;
CREATE INDEX jobs_work_mode_idx ON jobs (work_mode) WHERE work_mode IS NOT NULL;
CREATE INDEX jobs_book_id_idx ON jobs (book_id) WHERE book_id IS NOT NULL;
CREATE INDEX jobs_skills_idx ON jobs USING GIN (skills);

-- +goose Down
DROP INDEX jobs_skills_idx;
DROP INDEX jobs_book_id_idx;
DROP INDEX jobs_work_mode_idx;
DROP INDEX jobs_closes_on_idx;
ALTER TABLE jobs
  DROP COLUMN apply_email,
  DROP COLUMN book_id,
  DROP COLUMN pair_ok,
  DROP COLUMN skills,
  DROP COLUMN closes_on,
  DROP COLUMN starts_on,
  DROP COLUMN work_mode,
  DROP COLUMN duration_months,
  DROP COLUMN stipend_tnd;
