-- +goose Up
-- Sprint 3, collection: the companies whose careers pages are read, each collection run, and the review queue
-- (« Rien n'arrive aux étudiants sans être vérifié ici »).
CREATE TABLE job_sources (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company text NOT NULL CHECK (length(company) BETWEEN 1 AND 200),
  careers_url text NOT NULL CHECK (length(careers_url) <= 2000 AND careers_url ~ '^https?://'),
  -- kind is how the page is read: an applicant tracking system's public feed, or the page and its schema.org JobPosting data.
  kind text NOT NULL CHECK (kind IN ('lever', 'lever_eu', 'greenhouse', 'recruitee', 'workable', 'smartrecruiters', 'page')),
  board text NOT NULL DEFAULT '' CHECK (length(board) <= 200),
  -- places keeps the postings located in one of them (case-insensitive substring); empty keeps every posting.
  places text[] NOT NULL DEFAULT '{}',
  every_hours smallint NOT NULL DEFAULT 24 CHECK (every_hours BETWEEN 1 AND 720),
  enabled boolean NOT NULL DEFAULT true,
  state text NOT NULL DEFAULT 'idle' CHECK (state IN ('idle', 'running', 'ok', 'error')),
  last_run_at timestamptz,
  last_found integer NOT NULL DEFAULT 0,
  last_new integer NOT NULL DEFAULT 0,
  last_error text NOT NULL DEFAULT '' CHECK (length(last_error) <= 300),
  note text NOT NULL DEFAULT '' CHECK (length(note) <= 500),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX job_sources_url_uidx ON job_sources (lower(careers_url));

CREATE TABLE collect_runs (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  source_id uuid REFERENCES job_sources (id) ON DELETE SET NULL,
  kind text NOT NULL CHECK (kind IN ('collect', 'cleanup')),
  started_at timestamptz NOT NULL DEFAULT now(),
  finished_at timestamptz,
  found integer NOT NULL DEFAULT 0,
  inserted integer NOT NULL DEFAULT 0,
  duplicates integer NOT NULL DEFAULT 0,
  removed integer NOT NULL DEFAULT 0,
  error text NOT NULL DEFAULT '' CHECK (length(error) <= 300)
);
CREATE INDEX collect_runs_started_idx ON collect_runs (started_at DESC);

-- Offers stored before this migration were already shown to students: they stay published.
ALTER TABLE jobs
  ADD COLUMN review_status text NOT NULL DEFAULT 'published' CHECK (review_status IN ('pending', 'published', 'hidden')),
  ADD COLUMN origin text NOT NULL DEFAULT 'feed' CHECK (origin IN ('feed', 'site', 'link', 'book')),
  ADD COLUMN source_id uuid REFERENCES job_sources (id) ON DELETE SET NULL,
  ADD COLUMN reviewed_at timestamptz,
  ADD COLUMN reviewed_by uuid;
ALTER TABLE jobs ALTER COLUMN review_status SET DEFAULT 'pending';
UPDATE jobs SET origin = 'book' WHERE book_id IS NOT NULL;
CREATE INDEX jobs_review_idx ON jobs (review_status, created_at DESC);
CREATE INDEX jobs_source_id_idx ON jobs (source_id) WHERE source_id IS NOT NULL;
CREATE INDEX jobs_source_url_idx ON jobs (source_url);

-- +goose Down
DROP INDEX jobs_source_url_idx;
DROP INDEX jobs_source_id_idx;
DROP INDEX jobs_review_idx;
ALTER TABLE jobs
  DROP COLUMN reviewed_by,
  DROP COLUMN reviewed_at,
  DROP COLUMN source_id,
  DROP COLUMN origin,
  DROP COLUMN review_status;
DROP TABLE collect_runs;
DROP TABLE job_sources;
