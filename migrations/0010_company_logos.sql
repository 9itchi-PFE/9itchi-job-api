-- +goose Up
-- One logo per company, whatever its offers come from (a PFE book, a collected site, an offer typed by the team).
-- company_key is the name in lower case with single spaces, so that "Safran" and "SAFRAN " share one logo. The
-- image is a PNG the service already reduced (at most 256 px a side); no list ever reads it.
CREATE TABLE company_logos (
  company_key text PRIMARY KEY CHECK (length(company_key) BETWEEN 1 AND 200),
  company text NOT NULL CHECK (length(company) BETWEEN 1 AND 200),
  data bytea NOT NULL CHECK (length(data) BETWEEN 1 AND 524288),
  updated_by uuid,
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE company_logos;
