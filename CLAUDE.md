# 9itchi Job API
PFE offer board: collects careers pages, admin review queue, PFE books (PDF to AI-extracted topics), student preferences, saved jobs, alerts, public share link. Port 8084, DB `jobs`.

## Conventions (shared by every 9itchi Go service)
- `handlers/` thin (validate, authorize, call service, JSON) -> `services/` all logic, returns `(T, *models.ApiError)` -> `repositories/` only Postgres, plain errors (`ErrNotFound`, `ErrConflict`). Error body `{"error": "..."}`.
- DB calls use `repositories.QueryTimeout`; multi-table writes `Store.WithTx`; never select bytea in list queries.
- Schema: add `migrations/NNNN_name.sql` (goose, embedded, runs at startup). Never edit a merged migration.
- Auth: `Authorization: Bearer` AES-GCM-wrapped HS256 JWT (claims `id`, `email`, `role`, `typ`, `exp`; access only). `/admin/*` = `RequireRole("admin")`. `/internal/*` = `x-api-key` (`INTERNAL_API_KEY`), blocked by nginx.
- Events: exchange `9itchi.events` (topic, routing key = event name), names in `core/events.go`; empty `RABBITMQ_URL` = `LogPublisher`.
- Env only, validated in `utils/config.go`. Common: `PORT`, `ENVIRONMENT`, `DATABASE_URL`, `ITCHI_SECRET_KEY`, `ITCHI_ENCRYPTION_KEY`, `INTERNAL_API_KEY`, `INTERNAL_API_KEY_REQUIRED`. Never log tokens, passwords, PII.
- Tests: `{resource}_test.go`, testify, func-field fakes (no testify/mock), success + error paths. Repo tests: `//go:build integration`, embedded Postgres.
- Check: `gofmt -l .; go build ./... && go vet ./... && go test ./...`; `go test -tags integration -count=1 ./repositories/...`; `golangci-lint run`.

## Routes
- Public: `GET /public/jobs/:id` (published only, no recruiter email).
- User: `GET /jobs`, `/jobs/recommended`, `/jobs/counts`, `/jobs/:id`, `/jobs/:id/similar`; `PUT|DELETE /jobs/:id/save`; `GET|PUT /preferences`, `POST /preferences/preview`; `GET /books`, `/books/:id`, `/books/:id/pdf`.
- Admin: `/admin/sources` GET|POST (+ `monthly_cap`; out: `blocked_until`, `fail_count`, `calls_used`), `/:id` PATCH|DELETE, `POST /:id/run` (409 if running); `/admin/jobs` GET (`tab`, `source_id`, `origin` filters), `POST /import` (LinkedIn post text -> AI extract), `/:id` GET|PATCH, `POST /:id/publish|hide`; `/admin/books` GET, `POST /import`, `/:id` GET|PATCH|DELETE, `POST /:id/retry|publish`, `GET /:id/pdf`.
- Internal: `DELETE /internal/users/:id`, `GET /internal/jobs/:id` (only route with `apply_email`), `POST /internal/jobs/ingest`, `DELETE /internal/jobs/expired`, `POST /internal/books`, `POST /internal/sources/run-due`, `POST /internal/alerts/closing|matches`, `POST /internal/offers/read` (email-api: `{url, text?}` -> `{source, title, company, location, description, apply_email}`; 400 bad URL, 422 unreadable/no offer, 503 AI down).

## Data, peers, events
- Tables: `jobs` (`origin` feed|site|link|book|board), `job_preferences`, `saved_jobs`, `job_sources` (seeded 8 Tunisian companies `0006`, 13 boards `0011`; board columns `cursor`, `blocked_until`, `fail_count`, `monthly_cap`, `calls_month`, `calls_used`), `collect_runs`, `pfe_books`, `pfe_book_files` (bytea PDF, max 20 MiB), `company_logos`. Latest migration `0011_boards.sql`.
- Peers: `pkg/ai` (`/ai/jobs/extract`, `/ai/books/extract`). Called by schedule-api (run-due, expired, alerts), email-api (`/internal/jobs/:id`, `/internal/offers/read`).
- Publishes `job.closing_soon`, `jobs.matched`, `preferences.first_saved`. Consumes nothing.
- Env: `RABBITMQ_URL`, `AI_API_URL`, `ACCOUNT_API_URL`, `COLLECTOR_USER_AGENT`, `FRONTEND_URL`. Boards (optional): `ADZUNA_APP_ID`, `ADZUNA_APP_KEY`, `JSEARCH_API_KEY`, `THEIRSTACK_API_KEY`, `CAREERJET_API_KEY` (Careerjet v4 API key), `BOARD_QUERIES` (default `stage,internship,PFE,stagiaire`), `BOARD_COUNTRIES` (default `tn,fr`), `THEIRSTACK_COUNTRIES`.

## Domain rules
- Nothing reaches students until `review_status` = published (jobs, books, topics); unpublished = 404 everywhere.
- Dedup: `JobHash` = sha256(lower(trim(title)|company|location)); ingest is bulk upsert.
- Collectors: `core/feeds` `Detect(url)` -> lever, lever_eu, greenhouse, recruitee, workable, smartrecruiters, or `page` (schema.org JobPosting). Sources are `job_sources` rows (`every_hours`, `places`). robots.txt honored (group `9itchibot`, 404 = allow, error = deny), throttled, AI extraction capped per run (`maxExtract`). No LinkedIn scraping.
- Boards: `job_sources` rows whose kind is a board (`feeds.BoardKinds`: tanitjobs, keejob, remoteok, remotive, himalayas, jobicy, arbeitnow, landingjobs, weworkremotely, adzuna, jsearch, theirstack, careerjet). One file per board in `core/feeds`, registered in `feeds.Boards` (kind -> constructor; a keyed board returns nil without its key = disabled, `RunDue` skips it). A run reads one page from `cursor`, saves `Next`, counts paid `Calls` against `monthly_cap` (0 = none; `Due` skips a source at its cap this month). Breaker: 401/402/403 (`feeds.ErrAuth`) pause 24 h; other errors pause min(2^fail_count h, 24 h); success resets. `RunDue` reads up to 4 boards at once; AI extraction stays one source at a time (`extractMu`). Prefilter before AI (`services/prefilter.go` `keep`): internship word in title or job type, not senior, in `places`, posted <= 30 days, then URL and `JobHash` dedup, at most 20 AI calls per board run. Board offers: `origin` board, company of the offer, `source` = where an aggregator found it (`Posting.Source`) else the board name; always `pending` review.
- Free boards (no key, one page per run, `Next` = cursor, `Calls` 0): remoteok, remotive, himalayas, jobicy, arbeitnow, landingjobs (JSON), weworkremotely (RSS), tanitjobs, keejob (HTML listing page, robots.txt checked first). Their terms ask for attribution: `Posting.Source` names the board (« Remote OK », « Remotive », « Himalayas », « Jobicy », « Arbeitnow », « Landing.jobs », « We Work Remotely ») and the offer URL links back to it. Remotive terms: at most 4 reads a day, and its jobs must not be shown to collect signups (our offers need an account: check before enabling). Fixtures: `core/feeds/testdata/` (trimmed real responses).
- Match score: `JobSummary.match_score` (0-100, null without skills) from `repositories/job.go` `matchExpr`, also `sort=match`. Student skills = `skill` params + `job_preferences.skills`. Offer with skills: share covered; without: student skills named in its text / min(#skills, 5).
- Student offer links (`/internal/offers/read`, `services/offerread.go`): read once, never stored; LinkedIn (`linkedin.com`, `lnkd.in`) never fetched (422, paste the text); pasted text skips the fetch. `feeds.NewPublicReader` is SSRF-guarded: resolved public IPs only (no loopback, private, link-local/metadata, CGNAT, multicast, ULA), ports 80/443, <= 3 redirects, 15 s, 2 MiB, robots.txt re-read per link. JobPosting with title and description >= 200 chars skips the AI. The collector keeps `feeds.NewReader` (admin sources).
- Alerts: closing reminder 3 days before `closes_on`, once per saved job; match digest max 1/day/student. Claim released if publish fails. "Today" = Tunis time. job-api only emits events; notification-api picks channels.
- Book import runs in background (`importing` -> `draft` | `failed` -> `published`); retry takes over a stuck read. Expired cleanup default 60 days, min 7.

## Gotchas
- `pkg/account` client is an unused leftover; collectors live in `core/feeds`.
- `internal/testpdf` builds tiny PDFs for tests. Broker integration test needs `RABBITMQ_TEST_URL`.
