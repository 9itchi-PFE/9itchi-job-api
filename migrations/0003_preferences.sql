-- +goose Up
-- What the student wants (screen 1.3 « Ce que tu veux »): one row per user, used to pick offers and write letters.
-- NULL means not answered yet; the arrays hold short codes (topics) or names (skills, places).
CREATE TABLE job_preferences (
  user_id uuid PRIMARY KEY,
  topics text[] NOT NULL DEFAULT '{}' CHECK (cardinality(topics) <= 10),
  skills text[] NOT NULL DEFAULT '{}' CHECK (cardinality(skills) <= 30),
  places text[] NOT NULL DEFAULT '{}' CHECK (cardinality(places) <= 10),
  work_mode text CHECK (work_mode IS NULL OR work_mode IN ('on_site', 'hybrid', 'remote')),
  start_month date CHECK (start_month IS NULL OR extract(day FROM start_month) = 1),
  duration_months smallint CHECK (duration_months IS NULL OR duration_months BETWEEN 1 AND 12),
  paid_only boolean,
  team text CHECK (team IS NULL OR team IN ('solo', 'pair', 'both')),
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE job_preferences;
