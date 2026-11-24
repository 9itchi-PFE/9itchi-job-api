-- +goose Up
-- First companies with an office in Tunisia whose careers pages list PFE internships (checked in November 2026).
-- Boards shared with other countries keep only the postings located in Tunisia. Admins add and edit sources in « Collectes ».
INSERT INTO job_sources (company, careers_url, kind, board, places, every_hours, note) VALUES
  ('InstaDeep', 'https://jobs.eu.lever.co/instadeep', 'lever_eu', 'instadeep',
   '{Tunis,Tunisia,Tunisie}', 24, 'IA. Stages de fin d’études à Tunis sur Lever (UE).'),
  ('KPIT Engineering Tunisia', 'https://kpitengineering.recruitee.com', 'recruitee', 'kpitengineering',
   '{Sfax,Tunis,Tunisia,Tunisie}', 24, 'Automobile, logiciel embarqué. « End of Studies Project » à Sfax.'),
  ('Primatec Engineering', 'https://primatec.recruitee.com', 'recruitee', 'primatec',
   '{Sfax,Tunis,Tunisia,Tunisie}', 24, 'Automobile, validation logicielle. PFE à Sfax.'),
  ('SESAMm', 'https://job-boards.greenhouse.io/sesamm', 'greenhouse', 'sesamm',
   '{Tunis,Tunisia,Tunisie}', 24, 'IA et finance. Bureau à Tunis.'),
  ('Segula Technologies', 'https://careers.smartrecruiters.com/SegulaTechnologies', 'smartrecruiters', 'SegulaTechnologies',
   '{Tunis,Tunisia,Tunisie,Sousse,Sfax}', 24, 'Ingénierie. Sujets PFE IT et électronique.'),
  ('Medius', 'https://career.medius.com/jobs', 'page', '',
   '{Tunis,Tunisia,Tunisie}', 24, 'Logiciel. Département « PFE - Tunis ».'),
  ('KPMG Tunisie', 'https://emplois-afrique.kpmg.com', 'page', '',
   '{Tunis}', 24, 'Conseil. Stagiaires PFE à Tunis (Lac III).'),
  ('Axe Finance', 'https://axefinance.factorialhr.com', 'page', '',
   '{Tunis,Tunisia,Tunisie}', 24, 'Fintech. Stages PFE à Tunis.')
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM job_sources WHERE careers_url IN (
  'https://jobs.eu.lever.co/instadeep', 'https://kpitengineering.recruitee.com', 'https://primatec.recruitee.com',
  'https://job-boards.greenhouse.io/sesamm', 'https://careers.smartrecruiters.com/SegulaTechnologies',
  'https://career.medius.com/jobs', 'https://emplois-afrique.kpmg.com', 'https://axefinance.factorialhr.com');
