-- +goose Up
-- Sprint 3, offers screens: PFE books (all the topics a company publishes in one document),
-- the per-topic fields a book gives (reference, PDF page, places, topic) and the offers each student saves.
CREATE TABLE pfe_books (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company text NOT NULL CHECK (length(company) BETWEEN 1 AND 200),
  sector text CHECK (sector IS NULL OR length(sector) BETWEEN 1 AND 80),
  city text CHECK (city IS NULL OR length(city) BETWEEN 1 AND 80),
  title text NOT NULL CHECK (length(title) BETWEEN 1 AND 200),
  summary text NOT NULL DEFAULT '' CHECK (length(summary) <= 1000),
  year smallint NOT NULL CHECK (year BETWEEN 2020 AND 2100),
  published_on date NOT NULL,
  pdf_url text CHECK (pdf_url IS NULL OR (length(pdf_url) <= 2000 AND pdf_url LIKE 'https://%')),
  pages smallint CHECK (pages IS NULL OR pages BETWEEN 1 AND 500),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pfe_books_published_on_idx ON pfe_books (published_on DESC);

-- No book existed before this migration, so any book_id already stored points nowhere.
UPDATE jobs SET book_id = NULL WHERE book_id IS NOT NULL;
ALTER TABLE jobs
  ADD CONSTRAINT jobs_book_id_fkey FOREIGN KEY (book_id) REFERENCES pfe_books (id) ON DELETE SET NULL,
  ADD COLUMN ref text CHECK (ref IS NULL OR length(ref) BETWEEN 1 AND 20),
  ADD COLUMN pdf_page smallint CHECK (pdf_page IS NULL OR pdf_page BETWEEN 1 AND 500),
  ADD COLUMN places smallint CHECK (places IS NULL OR places BETWEEN 1 AND 50),
  ADD COLUMN topic text CHECK (topic IS NULL OR topic IN ('embedded', 'web', 'mobile', 'data', 'cloud', 'security', 'networks'));
CREATE INDEX jobs_topic_idx ON jobs (topic) WHERE topic IS NOT NULL;

CREATE TABLE saved_jobs (
  user_id uuid NOT NULL,
  job_id uuid NOT NULL REFERENCES jobs (id) ON DELETE CASCADE,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_id, job_id)
);
CREATE INDEX saved_jobs_job_id_idx ON saved_jobs (job_id);

-- +goose Down
DROP TABLE saved_jobs;
DROP INDEX jobs_topic_idx;
ALTER TABLE jobs
  DROP COLUMN topic,
  DROP COLUMN places,
  DROP COLUMN pdf_page,
  DROP COLUMN ref,
  DROP CONSTRAINT jobs_book_id_fkey;
DROP TABLE pfe_books;
