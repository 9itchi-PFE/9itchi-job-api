package repositories

import (
	"context"
	"strings"
	"unicode"

	"9itchi-job-api/models/db"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"
)

// accented and plain fold the offers' text like the service folds the terms: plain[i] is accented[i] in lower case
// without its accent (upper case listed too, so the fold does not depend on the database locale).
const accented = "àáâãäåāçćčèéêëēėęìíîïīñńòóôõöøōùúûüūýÿžšÀÁÂÃÄÅĀÇĆČÈÉÊËĒĖĘÌÍÎÏĪÑŃÒÓÔÕÖØŌÙÚÛÜŪÝŸŽŠ"

var plain = func() string {
	var b strings.Builder
	for _, r := range accented {
		base := []rune(norm.NFD.String(string(r)))[0]
		if r == 'ø' || r == 'Ø' {
			base = 'o'
		}
		b.WriteRune(unicode.ToLower(base))
	}
	return b.String()
}()

// companySearchSQL groups the published offers open on $2 whose folded title + description contain one of the terms
// $1 (a phrase each), and whose folded location contains one of $3 (none = any), by company: the companies with the
// most terms first, then the newest. $4/$5 fold accents, $6 limits.
const companySearchSQL = `
WITH hit AS (
  SELECT j.id, j.company, j.title, j.description, j.location, j.source_url, j.apply_email, j.posted_at,
    lower(regexp_replace(btrim(j.company), '\s+', ' ', 'g')) AS company_key,
    (SELECT count(*) FROM unnest($1::text[]) t WHERE d.doc @@ phraseto_tsquery('simple', t))::int AS hits
  FROM jobs j
  CROSS JOIN LATERAL (SELECT to_tsvector('simple', translate(lower(j.title || ' ' || j.description), $4, $5)) AS doc) d
  WHERE j.review_status = 'published' AND (j.closes_on IS NULL OR j.closes_on >= $2::date)
    AND (cardinality($3::text[]) = 0 OR EXISTS (
      SELECT 1 FROM unnest($3::text[]) w WHERE translate(lower(j.location), $4, $5) LIKE '%' || w || '%'))
), g AS (
  SELECT company_key, max(hits) AS best, max(posted_at) AS newest,
    (array_agg(title ORDER BY posted_at DESC, id))[1:20] AS titles,
    coalesce((array_agg(apply_email ORDER BY posted_at DESC, id) FILTER (WHERE apply_email IS NOT NULL))[1:5], '{}') AS apply_emails,
    (array_agg(source_url ORDER BY posted_at DESC, id))[1:5] AS urls
  FROM hit WHERE hits > 0 GROUP BY company_key
), n AS (
  SELECT DISTINCT ON (company_key) company_key, company, description, location
  FROM hit WHERE hits > 0 ORDER BY company_key, posted_at DESC, id
)
SELECT n.company, g.company_key, n.description, n.location, g.titles, g.apply_emails, g.urls
FROM g JOIN n USING (company_key)
ORDER BY g.best DESC, g.newest DESC, g.company_key
LIMIT $6`

func (r *jobRepository) SearchCompanies(ctx context.Context, s db.CompanySearch) ([]*db.CompanyOffers, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	words := s.LocationWords
	if words == nil {
		words = []string{}
	}
	rows, err := r.store.Conn(ctx).Query(ctx, companySearchSQL, s.Terms, s.OpenOn, words, accented, plain, s.Limit)
	if err != nil {
		return nil, MapError(err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[db.CompanyOffers])
	if err != nil {
		return nil, MapError(err)
	}
	return items, nil
}
