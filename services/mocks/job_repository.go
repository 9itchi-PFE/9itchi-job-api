package mocks

import (
	"context"
	"time"

	"9itchi-job-api/models/db"
)

// JobRepository is a hand-written mock of repositories.JobRepository.
type JobRepository struct {
	SearchFn          func(ctx context.Context, f db.JobFilter) ([]*db.JobSummary, int, error)
	GetByIDFn         func(ctx context.Context, id string) (*db.Job, error)
	UpsertFn          func(ctx context.Context, j *db.Job) (bool, bool, error)
	DeleteOlderThanFn func(ctx context.Context, cutoff time.Time) (int64, error)

	Upserted []*db.Job
	Filter   db.JobFilter
	Cutoff   time.Time
}

func (m *JobRepository) Search(ctx context.Context, f db.JobFilter) ([]*db.JobSummary, int, error) {
	m.Filter = f
	return m.SearchFn(ctx, f)
}

func (m *JobRepository) GetByID(ctx context.Context, id string) (*db.Job, error) {
	return m.GetByIDFn(ctx, id)
}

func (m *JobRepository) Upsert(ctx context.Context, j *db.Job) (bool, bool, error) {
	m.Upserted = append(m.Upserted, j)
	return m.UpsertFn(ctx, j)
}

func (m *JobRepository) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	m.Cutoff = cutoff
	return m.DeleteOlderThanFn(ctx, cutoff)
}
