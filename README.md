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
| GET | `/jobs/recommended` | user | RecommendedJobs (501, needs ai-api) |
| GET | `/jobs/counts` | user | JobCounts |
| GET | `/jobs/:id` | user | GetJob |
| GET | `/jobs/:id/similar` | user | SimilarJobs |
| PUT | `/jobs/:id/save` | user | SaveJob (204) |
| DELETE | `/jobs/:id/save` | user | UnsaveJob (204) |
| GET | `/books` | user | ListBooks |
| GET | `/books/:id` | user | GetBook |
| GET | `/internal/jobs/:id` | internal (`x-api-key`) | ApplyInfo: a published offer with `apply_email`, `closes_on` and `open`, for email-api |
| POST | `/internal/jobs/ingest` | internal (`x-api-key`) | IngestJobs |
| DELETE | `/internal/jobs/expired` | internal (`x-api-key`) | CleanupExpired |
| POST | `/internal/books` | internal (`x-api-key`) | CreateBook (201) |
| POST | `/internal/sources/run-due` | internal (`x-api-key`) | RunDueSources (202) |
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

## Collection and review (sprint 3)

**Nothing reaches students without an admin's check.** Every offer has a `review_status` (`pending`, `published`, `hidden`) and an `origin` (`site` collected from a careers page, `link` pasted by an admin, `book`, `feed`). Student endpoints only return published offers. New offers start `pending`; `POST /internal/jobs/ingest` takes `"publish": true` for data already checked. Offers stored before migration `0005` stay published.

**Sources** (`job_sources`) are company careers pages. The collector reads, in this order of preference:
- the public feed of the company's applicant tracking system: Lever (`api.lever.co`, `api.eu.lever.co`), Greenhouse (`boards-api.greenhouse.io`), Recruitee (`{board}.recruitee.com/api/offers/`), Workable (`apply.workable.com/api/v1/widget/accounts/{board}`), SmartRecruiters (`api.smartrecruiters.com`);
- otherwise the page itself: its schema.org `JobPosting` data (what Google Jobs reads), else the offer pages it links to on the same site. Pages are read only where `robots.txt` allows (our group `9itchibot`, else `*`; an unreadable robots.txt allows nothing), at most 40 pages per run, one per second.

The kind and board are guessed from the URL (`jobs.eu.lever.co/instadeep` gives `lever_eu`, `instadeep`). `places` keeps postings located in Tunisia on boards shared with other countries. A run keeps internships (PFE, stage, intern, fin d'études...), skips offers already stored (same URL), asks ai-api (`POST /ai/jobs/extract`) for the PFE fields and keeps only final-year internships, then stores them pending, at most 60 AI calls per run. If ai-api is down, offers are stored as found for the admin to complete. Runs go on in the background (`202`); `state`, `last_found`, `last_new` and `last_error` show the result. schedule-api calls `POST /internal/sources/run-due` (each source has `every_hours`, default 24). Migration `0006` adds the first eight companies.

**LinkedIn** is not scraped (its terms forbid it). An admin pastes a post and its link into `POST /admin/jobs/import`; ai-api reads it and the offer waits in the queue.

**Review** (`GET /admin/jobs/:id`) shows four automatic checks: the company is a known source or PFE book company, the deadline has not passed, the subject is at least two sentences with skills, the start date is given.

`COLLECTOR_USER_AGENT` (default `9itchiBot/1.0 (+https://9itchi.tn/bot)`) identifies the collector to the sites it reads.
