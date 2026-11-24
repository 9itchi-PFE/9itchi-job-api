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
| GET | `/jobs/:id` | user | GetJob |
| POST | `/internal/jobs/ingest` | internal (`x-api-key`) | IngestJobs |
| DELETE | `/internal/jobs/expired` | internal (`x-api-key`) | CleanupExpired |

### GET /jobs

Query: `q` (keyword, PostgreSQL `websearch_to_tsquery` over title/company/description; supports `"phrase"`, `-exclude`, `or`), `location` (case-insensitive substring), `contract_type` (`full_time|part_time|contract|internship|freelance|other`), `posted_after` (`YYYY-MM-DD`), PFE chips `paid`, `flexible` (hybrid or remote), `easy_apply` (1-click apply possible), `pair_ok` (booleans), `include_closed` (offers past their `closes_on` are hidden unless true), `sort` (`date` default, or `relevance` = `ts_rank`, only with `q`), `page` (default 1), `page_size` (default 20, max 100).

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

`job_preferences` keeps one row per student: `topics` (codes `embedded, web, mobile, data, cloud, security, networks`), `skills`, `places` (city or country names, plus `remote` and `anywhere`), `work_mode` (`on_site|hybrid|remote`), `start_month` (`YYYY-MM`), `duration_months`, `paid_only`, `team` (`solo|pair|both`). `null` is a question not answered yet; responses carry `unanswered`. `PUT` replaces every answer. `POST /preferences/preview` counts the open offers for choices not saved yet (« 43 offres pour toi »): an offer passes a point it says nothing about (no skills listed, no work mode, no duration, no start date). Topics do not filter yet (offers have no topic). Migration `0003`.
