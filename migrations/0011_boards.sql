-- +goose Up
-- Job boards and aggregators: sources read by query (« stage », « PFE »...), not by company. Each run reads one page
-- of results and saves where to start next (cursor). A board that refuses the key or fails is paused (blocked_until,
-- fail_count); a keyed aggregator stops for the month once monthly_cap calls are used (0 = no cap).
ALTER TABLE job_sources DROP CONSTRAINT job_sources_kind_check;
ALTER TABLE job_sources ADD CONSTRAINT job_sources_kind_check CHECK (kind IN ('lever', 'lever_eu', 'greenhouse', 'recruitee',
  'workable', 'smartrecruiters', 'page', 'tanitjobs', 'keejob', 'remoteok', 'remotive', 'himalayas', 'jobicy', 'arbeitnow',
  'landingjobs', 'weworkremotely', 'adzuna', 'jsearch', 'theirstack', 'careerjet'));
ALTER TABLE job_sources
  ADD COLUMN cursor integer NOT NULL DEFAULT 0 CHECK (cursor >= 0),
  ADD COLUMN blocked_until timestamptz,
  ADD COLUMN fail_count smallint NOT NULL DEFAULT 0 CHECK (fail_count >= 0),
  ADD COLUMN monthly_cap integer NOT NULL DEFAULT 0 CHECK (monthly_cap >= 0),
  ADD COLUMN calls_month date,
  ADD COLUMN calls_used integer NOT NULL DEFAULT 0 CHECK (calls_used >= 0);

ALTER TABLE jobs DROP CONSTRAINT jobs_origin_check;
ALTER TABLE jobs ADD CONSTRAINT jobs_origin_check CHECK (origin IN ('feed', 'site', 'link', 'book', 'board'));

-- One source per board. The Tunisian boards wait for their robots.txt check and TheirStack for a key: an admin enables them.
-- Boards that need a key stay idle until it is set in the environment.
INSERT INTO job_sources (company, careers_url, kind, places, every_hours, enabled, note) VALUES
  ('Tanitjobs', 'https://www.tanitjobs.com', 'tanitjobs', '{}', 12, false, 'Site d’offres tunisien (lecture des pages).'),
  ('Keejob', 'https://www.keejob.com', 'keejob', '{}', 12, false, 'Site d’offres tunisien (lecture des pages).'),
  ('Remote OK', 'https://remoteok.com', 'remoteok', '{tunisia,tunisie,tunis,remote,worldwide,anywhere}', 24, true, 'API publique, offres à distance.'),
  ('Remotive', 'https://remotive.com', 'remotive', '{tunisia,tunisie,tunis,remote,worldwide,anywhere}', 24, false, 'API publique, offres à distance. Désactivé : CGU interdisent l''affichage derrière une inscription, à vérifier.'),
  ('Himalayas', 'https://himalayas.app', 'himalayas', '{tunisia,tunisie,tunis,remote,worldwide,anywhere}', 24, true, 'API publique, offres à distance.'),
  ('Jobicy', 'https://jobicy.com', 'jobicy', '{tunisia,tunisie,tunis,remote,worldwide,anywhere}', 24, true, 'API publique, offres à distance.'),
  ('Arbeitnow', 'https://www.arbeitnow.com', 'arbeitnow', '{tunisia,tunisie,tunis,remote,worldwide,anywhere}', 24, true, 'API publique (Europe).'),
  ('Landing.jobs', 'https://landing.jobs', 'landingjobs', '{tunisia,tunisie,tunis,remote,worldwide,anywhere}', 24, true, 'API publique (Europe).'),
  ('We Work Remotely', 'https://weworkremotely.com', 'weworkremotely', '{tunisia,tunisie,tunis,remote,worldwide,anywhere}', 24, true, 'Flux RSS, offres à distance.'),
  ('Adzuna', 'https://www.adzuna.com', 'adzuna', '{tunisia,tunisie,tunis,remote,worldwide,anywhere}', 24, true, 'Agrégateur, clé ADZUNA_APP_ID/ADZUNA_APP_KEY.'),
  ('JSearch', 'https://rapidapi.com/letscrape-6bRBa3QguO5/api/jsearch', 'jsearch', '{tunisia,tunisie,tunis,remote,worldwide,anywhere}', 24, true, 'Agrégateur, clé JSEARCH_API_KEY.'),
  ('TheirStack', 'https://theirstack.com', 'theirstack', '{tunisia,tunisie,tunis,remote,worldwide,anywhere}', 24, false, 'Agrégateur, clé THEIRSTACK_API_KEY.'),
  ('Careerjet', 'https://www.careerjet.com', 'careerjet', '{tunisia,tunisie,tunis,remote,worldwide,anywhere}', 24, true, 'Agrégateur, identifiant CAREERJET_AFFID.')
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM job_sources WHERE kind IN ('tanitjobs', 'keejob', 'remoteok', 'remotive', 'himalayas', 'jobicy', 'arbeitnow', 'landingjobs',
  'weworkremotely', 'adzuna', 'jsearch', 'theirstack', 'careerjet');
UPDATE jobs SET origin = 'feed' WHERE origin = 'board';
ALTER TABLE jobs DROP CONSTRAINT jobs_origin_check;
ALTER TABLE jobs ADD CONSTRAINT jobs_origin_check CHECK (origin IN ('feed', 'site', 'link', 'book'));
ALTER TABLE job_sources
  DROP COLUMN calls_used,
  DROP COLUMN calls_month,
  DROP COLUMN monthly_cap,
  DROP COLUMN fail_count,
  DROP COLUMN blocked_until,
  DROP COLUMN cursor;
ALTER TABLE job_sources DROP CONSTRAINT job_sources_kind_check;
ALTER TABLE job_sources ADD CONSTRAINT job_sources_kind_check CHECK (kind IN ('lever', 'lever_eu', 'greenhouse', 'recruitee',
  'workable', 'smartrecruiters', 'page'));
