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
	CountByBookFn     func(ctx context.Context, f db.JobFilter) (map[string]int, error)
	SaveFn            func(ctx context.Context, userID, jobID string) (bool, error)
	UnsaveFn          func(ctx context.Context, userID, jobID string) error
	IsSavedFn         func(ctx context.Context, userID, jobID string) (bool, error)

	Upserted []*db.Job
	// Filter is the last filter searched; Filters keeps them all.
	Filter  db.JobFilter
	Filters []db.JobFilter
	Cutoff  time.Time
}

func (m *JobRepository) Search(ctx context.Context, f db.JobFilter) ([]*db.JobSummary, int, error) {
	m.Filter = f
	m.Filters = append(m.Filters, f)
	return m.SearchFn(ctx, f)
}

func (m *JobRepository) CountByBook(ctx context.Context, f db.JobFilter) (map[string]int, error) {
	m.Filter = f
	return m.CountByBookFn(ctx, f)
}

func (m *JobRepository) Save(ctx context.Context, userID, jobID string) (bool, error) {
	return m.SaveFn(ctx, userID, jobID)
}

func (m *JobRepository) Unsave(ctx context.Context, userID, jobID string) error {
	return m.UnsaveFn(ctx, userID, jobID)
}

func (m *JobRepository) IsSaved(ctx context.Context, userID, jobID string) (bool, error) {
	if m.IsSavedFn == nil {
		return false, nil
	}
	return m.IsSavedFn(ctx, userID, jobID)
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
