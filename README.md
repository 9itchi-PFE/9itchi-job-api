# 9itchi-job-api

Opportunities board: aggregated/scraped job offers, search and filters, dedup, expiry cleanup, relevance.

Port `8084`, health `/health`.

## Endpoints

| Method | Path | Access | Handler |
|---|---|---|---|
| GET | `/jobs` | user | ListJobs |
| GET | `/preferences` | user | GetPreferences |
| PUT | `/preferences` | user | SavePreferences |
| POST | `/preferences/preview` | user | PreviewPreferences |
| GET | `/jobs/recommended` | user | RecommendedJobs: the first 10 offers of « Pour toi », closing soonest first |
| GET | `/public/jobs/:id` | none | PublicJob: a published offer for a shared link (no saved state, no recruiter address; `closed` once past its closing day; cached 5 min) |
| GET | `/public/logos` | none | ListLogos: every company that has a logo (`company`, `key`, `version`; cached 5 min) |
| GET | `/public/logos/:key` | none | GetLogo: a company's logo, PNG (cached 30 days: the URL carries `?v=<version>`) |
| GET | `/jobs/counts` | user | JobCounts |
| GET | `/jobs/:id` | user | GetJob |
| GET | `/jobs/:id/similar` | user | SimilarJobs |
| PUT | `/jobs/:id/save` | user | SaveJob (204) |
| DELETE | `/jobs/:id/save` | user | UnsaveJob (204) |
| GET | `/books` | user | ListBooks |
| GET | `/books/:id` | user | GetBook |
| GET | `/books/:id/pdf` | user | BookPDF (the PDF kept by 9itchi, published books only) |
| GET | `/internal/jobs/:id` | internal (`x-api-key`) | ApplyInfo: a published offer with `apply_email`, `closes_on` and `open`, for email-api |
| POST | `/internal/jobs/ingest` | internal (`x-api-key`) | IngestJobs |
| DELETE | `/internal/jobs/expired` | internal (`x-api-key`) | CleanupExpired |
| POST | `/internal/books` | internal (`x-api-key`) | CreateBook (201) |
| POST | `/internal/sources/run-due` | internal (`x-api-key`) | RunDueSources (202) |
| POST | `/internal/alerts/closing` | internal (`x-api-key`) | SendClosingAlerts: `{"sent": N, "failed": N}` |
| POST | `/internal/alerts/matches` | internal (`x-api-key`) | SendMatchAlerts: `{"sent": N, "failed": N}` |
| GET | `/admin/sources` | admin | ListSources |
| POST | `/admin/sources` | admin | CreateSource (201) |
| PATCH | `/admin/sources/:id` | admin | UpdateSource |
| DELETE | `/admin/sources/:id` | admin | DeleteSource (204) |
| POST | `/admin/sources/:id/run` | admin | RunSource (202) |
| GET | `/admin/jobs?tab=pending\|expired\|hidden` | admin | ListReview |
| POST | `/admin/jobs/import` | admin | ImportPost (201) |
| GET | `/admin/jobs/:id` | admin | GetReview |
| PATCH | `/admin/jobs/:id` | admin | EditReview |
| POST | `/admin/jobs/:id/publish` | admin | PublishJob |
| POST | `/admin/jobs/:id/hide` | admin | HideJob |
| GET | `/admin/books` | admin | ListAdminBooks (every book, in any state) |
| POST | `/admin/books/import` | admin | ImportBook (multipart `file` + optional `company`; 202) |
| GET | `/admin/books/:id` | admin | GetAdminBook (the book, its topics, what they have in common) |
| PATCH | `/admin/books/:id` | admin | EditBook |
| DELETE | `/admin/books/:id` | admin | DeleteBook (never published only; 409 otherwise) |
| POST | `/admin/books/:id/retry` | admin | RetryBook (202; 409 unless the reading failed or is stuck) |
| POST | `/admin/books/:id/publish` | admin | PublishBook |
| GET | `/admin/books/:id/pdf` | admin | BookPDF (any book) |
| PUT | `/admin/logos` | admin | UploadLogo: multipart `company` + `file` (PNG, JPEG or WebP, 2 MB max) |
| DELETE | `/admin/logos?company=` | admin | DeleteLogo |

### GET /jobs

Query: `q` (keyword, PostgreSQL `websearch_to_tsquery` over title/company/description, or a skill named exactly; supports `"phrase"`, `-exclude`, `or`), `location` (case-insensitive substring), `contract_type` (`full_time|part_time|contract|internship|freelance|other`), `posted_after` (`YYYY-MM-DD`), PFE chips `paid`, `flexible` (hybrid or remote), `easy_apply` (1-click apply possible), `pair_ok` (booleans), `include_closed` (offers past their `closes_on` are hidden unless true), `sort` (`date` default, or `relevance` = `ts_rank`, only with `q`), `page` (default 1), `page_size` (default 20, max 100).

Returns `{items, total, page, page_size}`. Items carry a 300-char `snippet`, never the full description; `GET /jobs/:id` returns the full job.

PFE fields on items and on the full job (all nullable except `skills`, `pair_ok`, `easy_apply`): `stipend_tnd` (monthly, TND), `duration_months`, `work_mode` (`on_site|hybrid|remote`), `closes_on` and, on the full job, `starts_on` (`YYYY-MM-DD`), `skills`, `pair_ok`, `book_id`, `easy_apply`. The 1-click apply address (`apply_email`) is stored but never returned.

### POST /internal/jobs/ingest

Integration seam for the external jobbot (Python Telegram job-finder): it pushes scraped jobs here. Max 500 jobs per call.

```
curl -X POST http://localhost:8084/internal/jobs/ingest \
  -H "x-api-key: $INTERNAL_API_KEY" -H "Content-Type: application/json" \
  -d '{
    "source": "jobbot",
    "jobs": [{
      "title": "Backend Go Developer",
      "company": "Acme",
      "location": "Tunis",
      "contract_type": "full-time",
      "source_url": "https://example.com/jobs/123",
      "description": "Build APIs in Go.",
      "posted_at": "2026-06-01T09:00:00Z",
      "stipend_tnd": 800,
      "duration_months": 6,
      "work_mode": "hybride",
      "starts_on": "2027-02-01",
      "closes_on": "2026-12-15",
      "skills": ["Go", "PostgreSQL"],
      "pair_ok": true,
      "apply_email": "rh@acme.example"
    }]
  }'
```

Fields per job: `title`, `company`, `source_url` (valid http/https URL) are required. `contract_type` is normalised (for example `Full-Time`, `CDI` -> `full_time`; `stage` -> `internship`), unknown or empty becomes `other`. `posted_at` is optional (RFC3339 or `YYYY-MM-DD`, default now, future dates clamped to now). Invalid jobs are rejected individually; the rest are stored.

Dedup: `sha256(lower(trim(title)) | lower(trim(company)) | lower(trim(location)))` with a unique index. A duplicate refreshes `posted_at`, `description` and the PFE fields only if its `posted_at` is newer. PFE fields are optional; a bad value rejects that item only (`work_mode` accepts French and English aliases such as `sur place`, `hybride`, `à distance`).

Response:

```
{"received": 1, "inserted": 1, "updated": 0, "rejected": 0, "errors": []}
```

`errors` is a list of `{index, reason}` for rejected jobs. A duplicate that is not newer counts in `received` only.

### DELETE /internal/jobs/expired

```
curl -X DELETE "http://localhost:8084/internal/jobs/expired?older_than_days=60" -H "x-api-key: $INTERNAL_API_KEY"
```

Deletes jobs with `posted_at` older than the cutoff. `older_than_days` defaults to 60, minimum 7. Returns `{"deleted": N}`.

## Events (RabbitMQ)

Optional. With `RABBITMQ_URL` set, `job.closing_soon` (a saved offer closes within 3 days) and `jobs.matched` (new offers fit a student, once a day at most) are published to the topic exchange `9itchi.events` (routing key = event name) as persistent JSON messages, each confirmed by the broker and carrying a message id consumers deduplicate on. Without the variable the event name is only logged.

A publish failure is logged and never fails the request (an alert that could not be raised is tried again, see Alerts). A broker that cannot be reached is left alone for 15 s, so it costs one short wait and not one per request; events raised meanwhile are lost (there is no outbox). Broker tests: `RABBITMQ_TEST_URL=amqp://guest:guest@localhost:5672/ go test -tags integration ./core/` (skipped without the variable).

## Alerts (sprint 6)

Two alerts of « Paramètres → Alertes » start here. job-api only raises the event: notification-api reads the student's settings and makes it a notification, an email, both or nothing. schedule-api calls both endpoints during the day in Tunis.

- `POST /internal/alerts/closing` raises `job.closing_soon` (`user_id`, `job_id`, `job_title`, `company`, `closes_on`, `days_left`) for each saved offer that is published and closes today or within 3 days. A saved offer is reminded once (`saved_jobs.closing_reminded_at`).
- `POST /internal/alerts/matches` raises `jobs.matched` (`user_id`, `count`) for each student with preferences who has open offers fitting them that became visible since their last digest (since they answered, the first time). A student is looked at once every 20 hours at most (`job_preferences.matches_notified_at`), so at most one digest a day; nothing is raised when nothing is new.

Each call takes 200 rows at most and claims them first (`FOR UPDATE SKIP LOCKED`), so several instances never raise the same alert twice. An event that could not be published gives its claim back and is counted in `failed`: the next call tries it again.

## Run

```
cp .env.example .env
go run main.go
```

## Test

```
go test ./...
go test -tags integration -count=1 ./repositories/...
```

## Preferences (screen 1.3 « Ce que tu veux »)

`job_preferences` keeps one row per student: `topics` (codes `embedded, web, mobile, data, cloud, security, networks`), `skills`, `places` (city or country names, plus `remote` and `anywhere`), `work_mode` (`on_site|hybrid|remote`), `start_month` (`YYYY-MM`), `duration_months`, `paid_only`, `team` (`solo|pair|both`). `null` is a question not answered yet; responses carry `unanswered`. `PUT` replaces every answer. `POST /preferences/preview` counts the open offers for choices not saved yet (« 43 offres pour toi »): an offer passes a point it says nothing about (no skills listed, no work mode, no duration, no start date). Topics filter offers through `jobs.topic`; an offer with no topic passes. Migration `0003`.

## Offers screen and PFE books (sprint 3)

- `GET /jobs` takes `tab=for_you|all|saved`: `for_you` applies the student's saved preferences (every open offer when none are saved), `saved` keeps the offers they saved. More filters: `topic`, `duration_months`, `start_month` (`YYYY-MM`), `work_mode`, `book_id`. `sort=match` with the CV skills repeated as `skill=` puts first the offers whose skills the CV covers best (share of the offer's skills, case-insensitive), then the ones closing soonest; `sort=closing` sorts by closing date. Items carry `saved`, `starts_on`, `topic`, and for book topics `ref`, `pdf_page`, `places`.
- `GET /jobs/counts` returns `{open, for_you, saved, new_today}`; « today » is the day in Tunis.
- `GET /jobs/:id` adds `saved` and `book` (`{id, company, sector, title, year, open_jobs}`) for an offer from a PFE book. `GET /jobs/:id/similar?limit=3` returns open offers close to it (same topic, shared skills), for the closed offer screen.
- `PUT` / `DELETE /jobs/:id/save` keep or forget an offer (idempotent, 404 for an unknown offer).
- PFE books (`pfe_books`): one document where a company publishes all its topics. `POST /internal/books` adds one (`pdf_url` must be https); its topics are then pushed to `/internal/jobs/ingest` with `book_id`, `ref`, `pdf_page`, `places` and `topic`. An unknown `book_id` rejects the item. `GET /books` lists books newest first with `open_jobs` and `for_you`; `GET /books/:id` adds every topic, closed ones included, in PDF page order.

Migration `0004` adds `pfe_books`, `saved_jobs` and the topic columns, and makes `jobs.book_id` a foreign key (book ids stored before it are cleared: no book existed).

## Importing a PFE book (sprint 7)

An admin drops the PDF of a book; ai-api proposes its topics; an admin checks them and publishes. Nothing of the book reaches students before that.

1. **Import** `POST /admin/books/import`: a PDF of 20 MB and 500 pages at most, with text (a scanned PDF is refused with 422: there is nothing to read). The PDF is kept in `pfe_book_files`, apart from the book, and no list reads it. The book is `importing` and the call returns at once (202). The admin page sends a batch one file per call; at most 2 books are read at once (`maxParallelReads`), the others wait their turn, still `importing`, and fail with `ai_unavailable` (« Réessayer ») if no slot frees within 20 minutes. When a waiting book starts, its `updated_at` moves, so « Réessayer » counts its stuck time from the real start.
2. **Reading**, in the background: the text of the pages goes to ai-api `POST /ai/books/extract` in runs of 20 000 bytes, 25 runs at most. Each topic becomes an offer with `review_status` `pending`, `origin` `book`, its `ref` and `pdf_page`; its source link is the book's page in the app (`FRONTEND_URL`). The book becomes `draft`, or `failed` with `import_error`: `ai_unavailable`, `no_topics`, `storage_error` or `already_known` (every topic found is already an offer elsewhere, as when the same book is imported twice). A topic already known outside the book is left where it is. A book too long to be read whole is a `draft` with `partial`. The pages are never logged.
3. **Check** `GET /admin/books/:id`: the topics with `ready` (a subject of 120 characters and at least one skill, as in the offers queue) and `common`, what the topics still to publish agree on. `PATCH /admin/books/:id` changes the book and applies `topics` (start, deadline, duration, stipend, place, work mode) to every topic not yet published; an empty field leaves them as they are. One topic is edited with `PATCH /admin/jobs/:id`.
4. **Publish** `POST /admin/books/:id/publish` with `job_ids`: the book and those topics are shown, together or not at all. The topics not chosen stay in the offers queue. More topics can be published later; the book keeps its first day.

`POST /admin/books/:id/retry` reads the stored PDF again after a failure, or when a reading has been going on for more than 25 minutes (the instance that read it died). `DELETE /admin/books/:id` removes a book that was never published, with its PDF and its topics.

Students: `GET /books` and `GET /books/:id` only know published books, and an offer whose book is not published is shown without it. `GET /books/:id` says `has_pdf` when 9itchi keeps the PDF, served by `GET /books/:id/pdf` (`application/pdf`, shown inline, `nosniff`). It answers byte ranges (`Range`, 206) and carries an `ETag`, so a viewer reads only the pages it shows; the service keeps the PDFs read lately in memory (120 MB, 15 min unread) so that those ranges do not each read the whole file from PostgreSQL.

## Company logos

One logo per company, whatever its offers come from (a PFE book, a collected site, an offer typed by the team). A company is matched by its name trimmed, in lower case, with single spaces (`Safran`, `SAFRAN ` share one logo). The team uploads a PNG, JPEG or WebP (an SVG is refused: it can carry a script); it is stored reduced to 256 px on its longest side, transparency kept, as a PNG (`company_logos`, migration 0010). Lists never read the images: the client reads `GET /public/logos` once and shows `GET /public/logos/<key>?v=<version>` on the offers of those companies, their initials otherwise.

## Collection and review (sprint 3)

**Nothing reaches students without an admin's check.** Every offer has a `review_status` (`pending`, `published`, `hidden`) and an `origin` (`site` collected from a careers page, `link` pasted by an admin, `book`, `feed`). Student endpoints only return published offers. New offers start `pending`; `POST /internal/jobs/ingest` takes `"publish": true` for data already checked. Offers stored before migration `0005` stay published.

**Sources** (`job_sources`) are company careers pages. The collector reads, in this order of preference:
- the public feed of the company's applicant tracking system: Lever (`api.lever.co`, `api.eu.lever.co`), Greenhouse (`boards-api.greenhouse.io`), Recruitee (`{board}.recruitee.com/api/offers/`), Workable (`apply.workable.com/api/v1/widget/accounts/{board}`), SmartRecruiters (`api.smartrecruiters.com`);
- otherwise the page itself: its schema.org `JobPosting` data (what Google Jobs reads), else the offer pages it links to on the same site. Pages are read only where `robots.txt` allows (our group `9itchibot`, else `*`; an unreadable robots.txt allows nothing), at most 40 pages per run, one per second.

The kind and board are guessed from the URL (`jobs.eu.lever.co/instadeep` gives `lever_eu`, `instadeep`). `places` keeps postings located in Tunisia on boards shared with other countries. A run keeps internships (PFE, stage, intern, fin d'études...), skips offers already stored (same URL), asks ai-api (`POST /ai/jobs/extract`) for the PFE fields and keeps only final-year internships, then stores them pending, at most 60 AI calls per run. If ai-api is down, offers are stored as found for the admin to complete. Runs go on in the background (`202`); `state`, `last_found`, `last_new` and `last_error` show the result. schedule-api calls `POST /internal/sources/run-due` (each source has `every_hours`, default 24). Migration `0006` adds the first eight companies.

**LinkedIn** is not scraped (its terms forbid it). An admin pastes a post and its link into `POST /admin/jobs/import`; ai-api reads it and the offer waits in the queue.

**Review** (`GET /admin/jobs/:id`) shows four automatic checks: the company is a known source or PFE book company, the deadline has not passed, the subject is at least two sentences with skills, the start date is given.

`FRONTEND_URL` (default `http://localhost:3000`) is where the app is served: the source link of an imported topic is `FRONTEND_URL/books/<id>`.

`COLLECTOR_USER_AGENT` (default `9itchiBot/1.0 (+https://9itchi.tn/bot)`) identifies the collector to the sites it reads.

## Account deletion

`DELETE /internal/users/:id` (`x-api-key`) is called by account-api before it deletes an account. Here it concerns the saved offers and what the student is looking for; the offers themselves stay. It runs in one transaction, answers `204`, and can be called again without harm (account-api retries until every service has answered). Nothing about the user is logged.

## First preferences

The first time a student saves what they are looking for (`PUT /preferences` with nothing saved before), the event `preferences.first_saved` (`user_id`) is published: statistics-api counts it as a step between signing up and subscribing. Changing the answers later announces nothing. A failed lookup or publish never fails the save.
