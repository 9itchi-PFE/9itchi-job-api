-- +goose Up
CREATE TABLE jobs (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  title text NOT NULL,
  company text NOT NULL,
  location text NOT NULL DEFAULT '',
  contract_type text NOT NULL DEFAULT 'other'
    CONSTRAINT jobs_contract_type_check CHECK (contract_type IN ('full_time','part_time','contract','internship','freelance','other')),
  source_url text NOT NULL,
  source text NOT NULL DEFAULT '',
  description text NOT NULL DEFAULT '',
  posted_at timestamptz NOT NULL DEFAULT now(),
  hash text NOT NULL,
  search tsvector GENERATED ALWAYS AS (
    setweight(to_tsvector('simple', title), 'A') ||
    setweight(to_tsvector('simple', company), 'B') ||
    setweight(to_tsvector('simple', description), 'C')
  ) STORED,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX jobs_hash_uidx ON jobs (hash);
CREATE INDEX jobs_posted_at_idx ON jobs (posted_at DESC);
CREATE INDEX jobs_contract_type_idx ON jobs (contract_type);
CREATE INDEX jobs_search_idx ON jobs USING GIN (search);

-- +goose Down
DROP TABLE jobs;
