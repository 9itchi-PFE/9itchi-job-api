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
	PublicIndexFn     func(ctx context.Context, openOn time.Time, limit int) ([]db.JobIndexEntry, error)
	PublicOffersFn    func(ctx context.Context, openOn time.Time, limit int) ([]*db.JobSummary, error)
	SaveFn            func(ctx context.Context, userID, jobID string) (bool, error)
	UnsaveFn          func(ctx context.Context, userID, jobID string) error
	IsSavedFn         func(ctx context.Context, userID, jobID string) (bool, error)
	GetByHashFn       func(ctx context.Context, hash string) (*db.Job, error)
	SetReviewFn       func(ctx context.Context, id, status, by string) (bool, error)
	EditFn            func(ctx context.Context, j *db.Job) error
	KnownURLsFn       func(ctx context.Context, urls []string) (map[string]bool, error)
	KnownCompaniesFn  func(ctx context.Context, names []string) (map[string]bool, error)
	StatsFn           func(ctx context.Context, since, today time.Time) (*db.CollectStats, error)
	SearchCompaniesFn func(ctx context.Context, s db.CompanySearch) ([]*db.CompanyOffers, error)
	Edited            *db.Job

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

func (m *JobRepository) GetByHash(ctx context.Context, hash string) (*db.Job, error) {
	return m.GetByHashFn(ctx, hash)
}

func (m *JobRepository) SetReview(ctx context.Context, id, status, by string) (bool, error) {
	return m.SetReviewFn(ctx, id, status, by)
}

func (m *JobRepository) Edit(ctx context.Context, j *db.Job) error {
	m.Edited = j
	return m.EditFn(ctx, j)
}

func (m *JobRepository) KnownURLs(ctx context.Context, urls []string) (map[string]bool, error) {
	if m.KnownURLsFn == nil {
		return map[string]bool{}, nil
	}
	return m.KnownURLsFn(ctx, urls)
}

func (m *JobRepository) KnownCompanies(ctx context.Context, names []string) (map[string]bool, error) {
	if m.KnownCompaniesFn == nil {
		return map[string]bool{}, nil
	}
	return m.KnownCompaniesFn(ctx, names)
}

func (m *JobRepository) Stats(ctx context.Context, since, today time.Time) (*db.CollectStats, error) {
	return m.StatsFn(ctx, since, today)
}

func (m *JobRepository) PublicIndex(ctx context.Context, openOn time.Time, limit int) ([]db.JobIndexEntry, error) {
	return m.PublicIndexFn(ctx, openOn, limit)
}

func (m *JobRepository) PublicOffers(ctx context.Context, openOn time.Time, limit int) ([]*db.JobSummary, error) {
	return m.PublicOffersFn(ctx, openOn, limit)
}

func (m *JobRepository) SearchCompanies(ctx context.Context, s db.CompanySearch) ([]*db.CompanyOffers, error) {
	return m.SearchCompaniesFn(ctx, s)
}
