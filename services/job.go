package services

import (
	"context"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/repositories"
)

// JobService holds all business logic for job. Handlers stay thin.
type JobService interface {
	// GET /jobs: search with keyword/location/contract/date filters
	ListJobs(ctx context.Context, userID string) (any, *models.ApiError)
	// GET /jobs/recommended: AI-matched offers for the profile
	RecommendedJobs(ctx context.Context, userID string) (any, *models.ApiError)
	// GET /jobs/:id: job detail
	GetJob(ctx context.Context, userID string, id string) (any, *models.ApiError)
	// POST /internal/jobs/ingest: bulk upsert from scrapers with dedup
	IngestJobs(ctx context.Context, req api.IngestJobsRequest) (any, *models.ApiError)
	// DELETE /internal/jobs/expired: remove expired offers
	CleanupExpired(ctx context.Context) (any, *models.ApiError)
}

type jobService struct {
	repo repositories.JobRepository
}

func NewJobService(repo repositories.JobRepository) JobService {
	return &jobService{repo: repo}
}

func (s *jobService) ListJobs(_ context.Context, _ string) (any, *models.ApiError) {
	return nil, models.NotImplemented()
}

func (s *jobService) RecommendedJobs(_ context.Context, _ string) (any, *models.ApiError) {
	return nil, models.NotImplemented()
}

func (s *jobService) GetJob(_ context.Context, _ string, _ string) (any, *models.ApiError) {
	return nil, models.NotImplemented()
}

func (s *jobService) IngestJobs(_ context.Context, _ api.IngestJobsRequest) (any, *models.ApiError) {
	return nil, models.NotImplemented()
}

func (s *jobService) CleanupExpired(_ context.Context) (any, *models.ApiError) {
	return nil, models.NotImplemented()
}
