package mocks

import (
	"context"
	"sync"
	"time"

	"9itchi-job-api/models/db"
)

// SourceRepository is a hand-written mock of repositories.SourceRepository.
type SourceRepository struct {
	mu        sync.Mutex
	ListFn    func(ctx context.Context) ([]*db.Source, error)
	GetByIDFn func(ctx context.Context, id string) (*db.Source, error)
	CreateFn  func(ctx context.Context, s *db.Source) (*db.Source, error)
	UpdateFn  func(ctx context.Context, s *db.Source) (*db.Source, error)
	DeleteFn  func(ctx context.Context, id string) error
	DueFn     func(ctx context.Context, now time.Time) ([]*db.Source, error)
	ClaimFn   func(ctx context.Context, id string) (bool, error)

	Saved    *db.Source
	Finished []Finished
	// Results are the whole Finish calls (cursor, pause, calls).
	Results []db.RunResult
	Runs    []db.Run
}

// Finished is one Finish call.
type Finished struct {
	ID, State       string
	Found, Inserted int
	Error           string
}

func (m *SourceRepository) List(ctx context.Context) ([]*db.Source, error) { return m.ListFn(ctx) }

func (m *SourceRepository) GetByID(ctx context.Context, id string) (*db.Source, error) {
	return m.GetByIDFn(ctx, id)
}

func (m *SourceRepository) Create(ctx context.Context, s *db.Source) (*db.Source, error) {
	m.Saved = s
	return m.CreateFn(ctx, s)
}

func (m *SourceRepository) Update(ctx context.Context, s *db.Source) (*db.Source, error) {
	m.Saved = s
	return m.UpdateFn(ctx, s)
}

func (m *SourceRepository) Delete(ctx context.Context, id string) error { return m.DeleteFn(ctx, id) }

func (m *SourceRepository) Due(ctx context.Context, now time.Time) ([]*db.Source, error) {
	return m.DueFn(ctx, now)
}

func (m *SourceRepository) Claim(ctx context.Context, id string) (bool, error) {
	if m.ClaimFn == nil {
		return true, nil
	}
	return m.ClaimFn(ctx, id)
}

func (m *SourceRepository) Finish(_ context.Context, id string, res db.RunResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Finished = append(m.Finished, Finished{ID: id, State: res.State, Found: res.Found, Inserted: res.Inserted, Error: res.Error})
	m.Results = append(m.Results, res)
	return nil
}

func (m *SourceRepository) Record(_ context.Context, run db.Run) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Runs = append(m.Runs, run)
	return nil
}
