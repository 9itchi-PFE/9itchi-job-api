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
| POST | `/internal/jobs/ingest` | internal (`x-api-key`) | IngestJobs |
| DELETE | `/internal/jobs/expired` | internal (`x-api-key`) | CleanupExpired |
| POST | `/internal/books` | internal (`x-api-key`) | CreateBook (201) |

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
