-- +goose Up
-- Screen 1.3 now lets the student pick several work modes and several durations, and no longer asks
-- « payé seulement » or « seul ou en binôme ». The single answers become one-element lists.
ALTER TABLE job_preferences
  ADD COLUMN work_modes text[] NOT NULL DEFAULT '{}' CHECK (work_modes <@ ARRAY['on_site', 'hybrid', 'remote']),
  ADD COLUMN durations smallint[] NOT NULL DEFAULT '{}' CHECK (cardinality(durations) <= 12 AND durations <@ ARRAY[1,2,3,4,5,6,7,8,9,10,11,12]::smallint[]);
UPDATE job_preferences SET
  work_modes = CASE WHEN work_mode IS NULL THEN '{}' ELSE ARRAY[work_mode] END,
  durations = CASE WHEN duration_months IS NULL THEN '{}' ELSE ARRAY[duration_months] END;
ALTER TABLE job_preferences DROP COLUMN work_mode, DROP COLUMN duration_months, DROP COLUMN paid_only, DROP COLUMN team;

-- +goose Down
ALTER TABLE job_preferences
  ADD COLUMN work_mode text CHECK (work_mode IS NULL OR work_mode IN ('on_site', 'hybrid', 'remote')),
  ADD COLUMN duration_months smallint CHECK (duration_months IS NULL OR duration_months BETWEEN 1 AND 12),
  ADD COLUMN paid_only boolean,
  ADD COLUMN team text CHECK (team IS NULL OR team IN ('solo', 'pair', 'both'));
UPDATE job_preferences SET work_mode = work_modes[1], duration_months = durations[1];
ALTER TABLE job_preferences DROP COLUMN work_modes, DROP COLUMN durations;
