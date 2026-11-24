-- +goose Up
-- When a student was last told about new offers for them (one digest a day at most), and when they were told that
-- a saved offer closes soon (once per saved offer).
ALTER TABLE job_preferences ADD COLUMN matches_notified_at timestamptz;
ALTER TABLE saved_jobs ADD COLUMN closing_reminded_at timestamptz;

-- Students who already answered start from today: their first digest only counts what is published from now on.
UPDATE job_preferences SET matches_notified_at = now();

-- The claim of the closing reminders reads the saved offers that were not told yet.
CREATE INDEX saved_jobs_closing_idx ON saved_jobs (job_id) WHERE closing_reminded_at IS NULL;

-- +goose Down
DROP INDEX saved_jobs_closing_idx;
ALTER TABLE saved_jobs DROP COLUMN closing_reminded_at;
ALTER TABLE job_preferences DROP COLUMN matches_notified_at;
