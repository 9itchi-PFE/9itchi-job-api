# 9itchi-job-api

Opportunities board: aggregated/scraped job offers, search and filters, dedup, expiry cleanup, relevance.

Port `8084`, health `/health`. Skeleton only: every endpoint returns `501 not implemented` until built.

## Endpoints

| Method | Path | Access | Handler |
|---|---|---|---|
| GET | `/jobs` | user | ListJobs |
| GET | `/jobs/recommended` | user | RecommendedJobs |
| GET | `/jobs/:id` | user | GetJob |
| POST | `/internal/jobs/ingest` | internal | IngestJobs |
| DELETE | `/internal/jobs/expired` | internal | CleanupExpired |

## Run

```
cp .env.example .env
go run main.go
```
