package repositories

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"9itchi-job-api/models/db"

	"github.com/jackc/pgx/v5"
)

// JobRepository is the only layer that touches PostgreSQL for job data.
type JobRepository interface {
	// Search returns one page of summaries plus the total matching count (Limit 0: the count only).
	Search(ctx context.Context, f db.JobFilter) ([]*db.JobSummary, int, error)
	// CountByBook counts the offers matching f in each PFE book (books with none are absent).
	CountByBook(ctx context.Context, f db.JobFilter) (map[string]int, error)
	// Save keeps an offer for a user (idempotent); false when the offer does not exist.
	Save(ctx context.Context, userID, jobID string) (bool, error)
	// Unsave forgets a saved offer (idempotent).
	Unsave(ctx context.Context, userID, jobID string) error
	IsSaved(ctx context.Context, userID, jobID string) (bool, error)
	// SetReview publishes or hides an offer (or puts it back to pending); false when the offer does not exist or is a
	// topic of an archived book (restore the book instead).
	SetReview(ctx context.Context, id, status, by string) (bool, error)
	// Edit replaces the editable fields of an offer (admin « Modifier »).
	Edit(ctx context.Context, j *db.Job) error
	// KnownURLs returns which of urls are already the source_url of an offer (a collection skips them).
	KnownURLs(ctx context.Context, urls []string) (map[string]bool, error)
	// KnownCompanies returns which of names (lower-cased) is a source company or a PFE book company.
	KnownCompanies(ctx context.Context, names []string) (map[string]bool, error)
	// Stats are the figures of the « Collectes » screen, since a time and on day today.
	Stats(ctx context.Context, since, today time.Time) (*db.CollectStats, error)
	GetByID(ctx context.Context, id string) (*db.Job, error)
	// GetByHash returns the offer with this dedup hash (title, company, location).
	GetByHash(ctx context.Context, hash string) (*db.Job, error)
	// Upsert inserts a job or, on hash conflict, refreshes posted_at/description only if the new posted_at is newer.
	// Both flags false means a duplicate that was not newer.
	Upsert(ctx context.Context, j *db.Job) (inserted, updated bool, err error)
	// DeleteOlderThan removes jobs posted before cutoff and returns the count.
	DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
	// PublicIndex lists the published offers still open on day openOn (id and last change), newest change first, for
	// the sitemap of the site.
	PublicIndex(ctx context.Context, openOn time.Time, limit int) ([]db.JobIndexEntry, error)
	// PublicOffers lists the published offers still open on day openOn as list rows (no description, no recruiter
	// address used), newest first.
	PublicOffers(ctx context.Context, openOn time.Time, limit int) ([]*db.JobSummary, error)
	// SearchCompanies groups by company the published offers still open whose title or description has one of the
	// terms (email-api's Recruiter Radar), the companies matching the most terms first.
	SearchCompanies(ctx context.Context, s db.CompanySearch) ([]*db.CompanyOffers, error)
}

type jobRepository struct {
	store *Store
}

func NewJobRepository(store *Store) JobRepository {
	return &jobRepository{store: store}
}

const summaryColumns = `id, title, company, location, contract_type, source_url, source, left(description, 300) AS snippet, posted_at,
  stipend_tnd, duration_months, work_mode, starts_on, closes_on, skills, pair_ok, book_id, apply_email IS NOT NULL AS easy_apply,
  ref, pdf_page, places, topic, review_status, origin, review_note, created_at`

const jobColumns = `id, title, company, location, contract_type, source_url, source, description, posted_at, hash,
  stipend_tnd, duration_months, work_mode, starts_on, closes_on, skills, pair_ok, book_id, ref, pdf_page, places, topic, apply_email,
  review_status, origin, source_id, reviewed_at, review_note, created_at, updated_at`

// matchExpr is how well the student's skills (me.ss) fit an offer, 0-100, NULL when the student has none: the share of
// the offer's skills they cover, counted out of at least 3 (an offer naming one skill the CV has is no 100 %), or, for
// an offer listing no skills, how many of them its text names, out of 5.
const matchExpr = `CASE WHEN cardinality(me.ss) = 0 THEN NULL
  WHEN cardinality(skills) > 0 THEN round(100.0 * (SELECT count(*) FROM unnest(skills) sk WHERE lower(sk) = ANY(me.ss)) / greatest(cardinality(skills), 3))::int
  ELSE least(100, round(100.0 * (SELECT count(*) FROM unnest(me.ss) s WHERE search @@ plainto_tsquery('simple', s)) / 5))::int END`

// pfeExpr tells a PFE opportunity: a book topic, an internship, or a title naming a PFE or an internship.
const pfeExpr = `(origin = 'book' OR contract_type = 'internship' OR title ~* '\m(pfe|stage|stagiaire|intern|internship|fin d.?[ée]tudes)')`

// likeEscaper escapes ILIKE wildcards in user input.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// query collects the conditions and arguments of one statement.
type query struct {
	conds []string
	args  []any
}

func (q *query) arg(v any) string {
	q.args = append(q.args, v)
	return fmt.Sprintf("$%d", len(q.args))
}

func (q *query) where() string {
	if len(q.conds) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(q.conds, " AND ")
}

// folded is a SQL expression in lower case without the accents of French and Arabic-transliterated names, so an admin
// search for « societe » finds « Société » (no unaccent extension needed).
func folded(expr string) string {
	return "translate(lower(" + expr + "), 'àâäáãéèêëíìîïóòôöõúùûüçñ', 'aaaaaeeeeiiiiooooouuuucn')"
}

// filterJobs turns a filter into conditions on table jobs. It returns the placeholder of the text query ("" when none).
func filterJobs(q *query, f db.JobFilter) string {
	qParam := ""
	if f.Query != "" {
		// Words of the title, company or description, or a skill named exactly (« React », « C++ »).
		qParam = q.arg(f.Query)
		q.conds = append(q.conds, "(search @@ websearch_to_tsquery('simple', "+qParam+") OR EXISTS (SELECT 1 FROM unnest(skills) sk WHERE lower(sk) = lower("+qParam+")))")
	}
	if f.Contains != "" {
		like := folded("'%' || " + q.arg(likeEscaper.Replace(f.Contains)) + " || '%'")
		q.conds = append(q.conds, "("+folded("title")+" LIKE "+like+" OR "+folded("company")+" LIKE "+like+")")
	}
	if f.Location != "" {
		q.conds = append(q.conds, "location ILIKE '%' || "+q.arg(likeEscaper.Replace(f.Location))+" || '%'")
	}
	if f.ContractType != "" {
		q.conds = append(q.conds, "contract_type = "+q.arg(f.ContractType))
	}
	if f.PostedAfter != nil {
		q.conds = append(q.conds, "posted_at >= "+q.arg(*f.PostedAfter))
	}
	if f.Paid {
		q.conds = append(q.conds, "stipend_tnd > 0")
	}
	if f.Flexible {
		q.conds = append(q.conds, "work_mode IN ('hybrid', 'remote')")
	}
	if f.EasyApply {
		q.conds = append(q.conds, "apply_email IS NOT NULL")
	}
	if f.PairOK {
		q.conds = append(q.conds, "pair_ok")
	}
	if len(f.Skills) > 0 {
		// Case-insensitive: preferences say « python », offers « Python ».
		q.conds = append(q.conds, "(cardinality(skills) = 0 OR EXISTS (SELECT 1 FROM unnest(skills) sk WHERE lower(sk) IN (SELECT lower(s) FROM unnest("+q.arg(f.Skills)+"::text[]) s)))")
	}
	if len(f.Places) > 0 {
		patterns := make([]string, len(f.Places))
		for i, p := range f.Places {
			patterns[i] = "%" + likeEscaper.Replace(p) + "%"
		}
		// An offer with no location passes, like the other preferences with an unknown value.
		place := "(COALESCE(location, '') = '' OR location ILIKE ANY(" + q.arg(patterns) + "::text[]))"
		if f.AnyRemote {
			place = "(" + place + " OR work_mode = 'remote')"
		}
		q.conds = append(q.conds, place)
	} else if f.AnyRemote {
		q.conds = append(q.conds, "work_mode = 'remote'")
	}
	if f.WorkMode != "" {
		q.conds = append(q.conds, "(work_mode IS NULL OR work_mode = "+q.arg(f.WorkMode)+")")
	}
	if len(f.WorkModes) > 0 {
		q.conds = append(q.conds, "(work_mode IS NULL OR work_mode = ANY("+q.arg(f.WorkModes)+"::text[]))")
	}
	if f.Duration > 0 {
		q.conds = append(q.conds, "(duration_months IS NULL OR duration_months = "+q.arg(f.Duration)+")")
	}
	if len(f.Durations) > 0 {
		q.conds = append(q.conds, "(duration_months IS NULL OR duration_months = ANY("+q.arg(f.Durations)+"::int[]))")
	}
	if f.StartMonth != nil {
		q.conds = append(q.conds, "(starts_on IS NULL OR date_trunc('month', starts_on) = "+q.arg(*f.StartMonth)+"::date)")
	}
	if len(f.Topics) > 0 {
		q.conds = append(q.conds, "(topic IS NULL OR topic = ANY("+q.arg(f.Topics)+"::text[]))")
	}
	if f.BookID != "" {
		q.conds = append(q.conds, "book_id = "+q.arg(f.BookID))
	}
	if f.ExcludeID != "" {
		q.conds = append(q.conds, "id <> "+q.arg(f.ExcludeID))
	}
	if f.OpenOn != nil {
		q.conds = append(q.conds, "(closes_on IS NULL OR closes_on >= "+q.arg(*f.OpenOn)+"::date)")
	}
	switch f.Review {
	case "":
		q.conds = append(q.conds, "review_status = 'published'")
	case db.ReviewAny:
		// The topics of an archived book left with it: they are no offer to look after.
		q.conds = append(q.conds, "review_status <> 'archived'")
	default:
		q.conds = append(q.conds, "review_status = "+q.arg(f.Review))
	}
	if f.ClosedBefore != nil {
		q.conds = append(q.conds, "closes_on < "+q.arg(*f.ClosedBefore)+"::date")
	}
	if f.VisibleSince != nil {
		q.conds = append(q.conds, "COALESCE(reviewed_at, created_at) >= "+q.arg(*f.VisibleSince))
	}
	if f.SourceID != "" {
		q.conds = append(q.conds, "source_id = "+q.arg(f.SourceID))
	}
	if f.Origin != "" {
		q.conds = append(q.conds, "origin = "+q.arg(f.Origin))
	}
	if f.SavedOnly && f.UserID != "" {
		q.conds = append(q.conds, "EXISTS (SELECT 1 FROM saved_jobs s WHERE s.job_id = jobs.id AND s.user_id = "+q.arg(f.UserID)+")")
	}
	return qParam
}

func (r *jobRepository) Search(ctx context.Context, f db.JobFilter) ([]*db.JobSummary, int, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()

	q := &query{}
	qParam := filterJobs(q, f)
	where := q.where()

	var total int
	if err := r.store.Conn(ctx).QueryRow(ctx, "SELECT count(*) FROM jobs"+where, q.args...).Scan(&total); err != nil {
		return nil, 0, MapError(err)
	}
	if f.Limit <= 0 {
		return []*db.JobSummary{}, total, nil
	}

	saved := "false AS saved"
	if f.UserID != "" {
		saved = "EXISTS (SELECT 1 FROM saved_jobs s WHERE s.job_id = jobs.id AND s.user_id = " + q.arg(f.UserID) + ") AS saved"
	}
	// me.ss is the student's skills: the CV skills given and those of the preferences, lower-cased.
	skills := q.arg(skillsOrEmpty(f.MatchSkills)) + "::text[]"
	if f.UserID != "" {
		skills += " || COALESCE((SELECT p.skills FROM job_preferences p WHERE p.user_id = " + q.arg(f.UserID) + "), '{}'::text[])"
	}
	me := " CROSS JOIN (SELECT ARRAY(SELECT DISTINCT lower(trim(x)) FROM unnest(" + skills + ") x WHERE trim(x) <> '') AS ss) me"
	order := "posted_at DESC, id"
	switch {
	case f.Order == db.OrderRelevance && qParam != "":
		order = "ts_rank(search, websearch_to_tsquery('simple', " + qParam + ")) DESC, posted_at DESC, id"
	case f.Order == db.OrderBook:
		order = "pdf_page ASC NULLS LAST, ref ASC NULLS LAST, title, id"
	case f.Order == db.OrderClosing:
		order = "closes_on ASC NULLS LAST, posted_at DESC, id"
	case f.Order == db.OrderMatch && (len(f.MatchSkills) > 0 || f.UserID != ""):
		// PFE opportunities first, then the best fit, then the newest.
		order = pfeExpr + " DESC, match_score DESC NULLS LAST, posted_at DESC, id"
	}
	stmt := "SELECT " + summaryColumns + ", " + saved + ", " + matchExpr + " AS match_score FROM jobs" + me + where +
		" ORDER BY " + order + " LIMIT " + q.arg(f.Limit) + " OFFSET " + q.arg(f.Offset)
	rows, err := r.store.Conn(ctx).Query(ctx, stmt, q.args...)
	if err != nil {
		return nil, 0, MapError(err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[db.JobSummary])
	if err != nil {
		return nil, 0, MapError(err)
	}
	return items, total, nil
}

func (r *jobRepository) CountByBook(ctx context.Context, f db.JobFilter) (map[string]int, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	q := &query{}
	filterJobs(q, f)
	q.conds = append(q.conds, "book_id IS NOT NULL")
	rows, err := r.store.Conn(ctx).Query(ctx, "SELECT book_id::text, count(*) FROM jobs"+q.where()+" GROUP BY book_id", q.args...)
	if err != nil {
		return nil, MapError(err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, MapError(err)
		}
		out[id] = n
	}
	return out, MapError(rows.Err())
}

func (r *jobRepository) Save(ctx context.Context, userID, jobID string) (bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var found bool
	err := r.store.Conn(ctx).QueryRow(ctx, `
WITH j AS (SELECT id FROM jobs WHERE id = $2),
ins AS (INSERT INTO saved_jobs (user_id, job_id) SELECT $1, id FROM j ON CONFLICT DO NOTHING)
SELECT EXISTS (SELECT 1 FROM j)`, userID, jobID).Scan(&found)
	return found, MapError(err)
}

func (r *jobRepository) Unsave(ctx context.Context, userID, jobID string) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	_, err := r.store.Conn(ctx).Exec(ctx, `DELETE FROM saved_jobs WHERE user_id = $1 AND job_id = $2`, userID, jobID)
	return MapError(err)
}

func (r *jobRepository) IsSaved(ctx context.Context, userID, jobID string) (bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var saved bool
	err := r.store.Conn(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM saved_jobs WHERE user_id = $1 AND job_id = $2)`, userID, jobID).Scan(&saved)
	return saved, MapError(err)
}

func (r *jobRepository) GetByID(ctx context.Context, id string) (*db.Job, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT `+jobColumns+` FROM jobs WHERE id = $1`, id)
	if err != nil {
		return nil, MapError(err)
	}
	j, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.Job])
	return j, MapError(err)
}

func (r *jobRepository) GetByHash(ctx context.Context, hash string) (*db.Job, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT `+jobColumns+` FROM jobs WHERE hash = $1`, hash)
	if err != nil {
		return nil, MapError(err)
	}
	j, err := pgx.CollectOneRow(rows, pgx.RowToAddrOfStructByName[db.Job])
	return j, MapError(err)
}

func (r *jobRepository) Upsert(ctx context.Context, j *db.Job) (bool, bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var inserted bool
	err := r.store.Conn(ctx).QueryRow(ctx, `
INSERT INTO jobs (title, company, location, contract_type, source_url, source, description, posted_at, hash,
  stipend_tnd, duration_months, work_mode, starts_on, closes_on, skills, pair_ok, book_id, apply_email, ref, pdf_page, places, topic,
  review_status, origin, source_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23, $24, $25)
ON CONFLICT (hash) DO UPDATE SET
  posted_at = EXCLUDED.posted_at,
  description = EXCLUDED.description,
  stipend_tnd = EXCLUDED.stipend_tnd,
  duration_months = EXCLUDED.duration_months,
  work_mode = EXCLUDED.work_mode,
  starts_on = EXCLUDED.starts_on,
  closes_on = EXCLUDED.closes_on,
  skills = EXCLUDED.skills,
  pair_ok = EXCLUDED.pair_ok,
  book_id = EXCLUDED.book_id,
  apply_email = EXCLUDED.apply_email,
  ref = EXCLUDED.ref,
  pdf_page = EXCLUDED.pdf_page,
  places = EXCLUDED.places,
  topic = EXCLUDED.topic,
  updated_at = now()
WHERE EXCLUDED.posted_at > jobs.posted_at
RETURNING (xmax = 0) AS inserted`,
		j.Title, j.Company, j.Location, j.ContractType, j.SourceURL, j.Source, j.Description, j.PostedAt, j.Hash,
		j.StipendTND, j.DurationMonths, j.WorkMode, j.StartsOn, j.ClosesOn, skillsOrEmpty(j.Skills), j.PairOK, j.BookID, j.ApplyEmail,
		j.Ref, j.PdfPage, j.Places, j.Topic,
		reviewOrPending(j.ReviewStatus), originOrFeed(j.Origin), j.SourceID,
	).Scan(&inserted)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// conflict and the existing row is as new or newer: untouched
			return false, false, nil
		}
		return false, false, MapError(err)
	}
	return inserted, !inserted, nil
}

func (r *jobRepository) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	tag, err := r.store.Conn(ctx).Exec(ctx, `DELETE FROM jobs WHERE posted_at < $1`, cutoff)
	if err != nil {
		return 0, MapError(err)
	}
	return tag.RowsAffected(), nil
}

// reviewOrPending: a new offer waits for an admin unless the caller says otherwise. An update never changes the review state.
func reviewOrPending(s string) string {
	if s == "" {
		return db.ReviewPending
	}
	return s
}

func originOrFeed(s string) string {
	if s == "" {
		return db.OriginFeed
	}
	return s
}

// skillsOrEmpty keeps the NOT NULL skills column satisfied.
func skillsOrEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (r *jobRepository) SetReview(ctx context.Context, id, status, by string) (bool, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var reviewer any
	if by != "" {
		reviewer = by
	}
	// A published offer no longer needs the note saying why it waited.
	tag, err := r.store.Conn(ctx).Exec(ctx, `
UPDATE jobs SET review_status = $2, reviewed_at = now(), reviewed_by = $3, updated_at = now(),
  review_note = CASE WHEN $2 = 'published' THEN NULL ELSE review_note END
WHERE id = $1 AND review_status <> 'archived'`,
		id, status, reviewer)
	if err != nil {
		return false, MapError(err)
	}
	return tag.RowsAffected() > 0, nil
}

func (r *jobRepository) Edit(ctx context.Context, j *db.Job) error {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	tag, err := r.store.Conn(ctx).Exec(ctx, `
UPDATE jobs SET title = $2, company = $3, location = $4, description = $5, stipend_tnd = $6, duration_months = $7, work_mode = $8,
  starts_on = $9, closes_on = $10, skills = $11, pair_ok = $12, topic = $13, apply_email = $14, updated_at = now()
WHERE id = $1`,
		j.ID, j.Title, j.Company, j.Location, j.Description, j.StipendTND, j.DurationMonths, j.WorkMode,
		j.StartsOn, j.ClosesOn, skillsOrEmpty(j.Skills), j.PairOK, j.Topic, j.ApplyEmail)
	if err != nil {
		return MapError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *jobRepository) KnownURLs(ctx context.Context, urls []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(urls) == 0 {
		return out, nil
	}
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `SELECT DISTINCT source_url FROM jobs WHERE source_url = ANY($1::text[])`, urls)
	if err != nil {
		return nil, MapError(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, MapError(err)
	}
	for _, u := range found {
		out[u] = true
	}
	return out, nil
}

func (r *jobRepository) KnownCompanies(ctx context.Context, names []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(names) == 0 {
		return out, nil
	}
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `
SELECT lower(company) FROM job_sources WHERE lower(company) = ANY($1::text[])
UNION SELECT lower(company) FROM pfe_books WHERE lower(company) = ANY($1::text[])`, names)
	if err != nil {
		return nil, MapError(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, MapError(err)
	}
	for _, n := range found {
		out[n] = true
	}
	return out, nil
}

func (r *jobRepository) Stats(ctx context.Context, since, today time.Time) (*db.CollectStats, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	var s db.CollectStats
	err := r.store.Conn(ctx).QueryRow(ctx, `
SELECT
  count(*) FILTER (WHERE review_status = 'published' AND (closes_on IS NULL OR closes_on >= $2::date))::int,
  count(*) FILTER (WHERE review_status = 'published' AND (closes_on IS NULL OR closes_on >= $2::date) AND book_id IS NOT NULL)::int,
  count(*) FILTER (WHERE created_at >= $1)::int,
  (SELECT coalesce(sum(duplicates), 0) FROM collect_runs WHERE started_at >= $1)::int,
  (SELECT coalesce(sum(removed), 0) FROM collect_runs WHERE kind = 'cleanup' AND started_at >= $1)::int,
  count(*) FILTER (WHERE review_status = 'pending')::int
FROM jobs`, since, today).Scan(&s.Online, &s.OnlineFromBook, &s.New24h, &s.Duplicates24h, &s.Expired, &s.Pending)
	if err != nil {
		return nil, MapError(err)
	}
	return &s, nil
}

func (r *jobRepository) PublicIndex(ctx context.Context, openOn time.Time, limit int) ([]db.JobIndexEntry, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, `
SELECT id::text, updated_at FROM jobs
WHERE review_status = 'published' AND (closes_on IS NULL OR closes_on >= $1::date)
ORDER BY updated_at DESC, id LIMIT $2`, openOn, limit)
	if err != nil {
		return nil, MapError(err)
	}
	defer rows.Close()
	out := []db.JobIndexEntry{}
	for rows.Next() {
		var e db.JobIndexEntry
		if err := rows.Scan(&e.ID, &e.UpdatedAt); err != nil {
			return nil, MapError(err)
		}
		out = append(out, e)
	}
	return out, MapError(rows.Err())
}

func (r *jobRepository) PublicOffers(ctx context.Context, openOn time.Time, limit int) ([]*db.JobSummary, error) {
	ctx, cancel := QueryTimeout(ctx)
	defer cancel()
	rows, err := r.store.Conn(ctx).Query(ctx, "SELECT "+summaryColumns+", false AS saved, NULL::int AS match_score FROM jobs "+
		"WHERE review_status = 'published' AND (closes_on IS NULL OR closes_on >= $1::date) "+
		"ORDER BY posted_at DESC, id LIMIT $2", openOn, limit)
	if err != nil {
		return nil, MapError(err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[db.JobSummary])
	if err != nil {
		return nil, MapError(err)
	}
	return items, nil
}
