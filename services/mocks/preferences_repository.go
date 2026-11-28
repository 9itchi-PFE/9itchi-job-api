package mocks

import (
	"context"

	"9itchi-job-api/models/db"
	"9itchi-job-api/repositories"
)

// PreferencesRepository is a hand-written mock of repositories.PreferencesRepository.
type PreferencesRepository struct {
	GetFn      func(ctx context.Context, userID string) (*db.Preferences, error)
	SaveFn     func(ctx context.Context, p *db.Preferences) (*db.Preferences, error)
	TopTermsFn func(ctx context.Context, limit int) ([]string, error)
	Saved      *db.Preferences
}

func (m *PreferencesRepository) Get(ctx context.Context, userID string) (*db.Preferences, error) {
	if m.GetFn == nil {
		return nil, repositories.ErrNotFound
	}
	return m.GetFn(ctx, userID)
}

func (m *PreferencesRepository) Save(ctx context.Context, p *db.Preferences) (*db.Preferences, error) {
	m.Saved = p
	if m.SaveFn != nil {
		return m.SaveFn(ctx, p)
	}
	out := *p
	return &out, nil
}

func (m *PreferencesRepository) TopTerms(ctx context.Context, limit int) ([]string, error) {
	if m.TopTermsFn == nil {
		return nil, nil
	}
	return m.TopTermsFn(ctx, limit)
}
