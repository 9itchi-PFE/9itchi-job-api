package mocks

import (
	"context"

	"9itchi-job-api/models/db"
)

// PreferencesRepository is a hand-written mock of repositories.PreferencesRepository.
type PreferencesRepository struct {
	GetFn  func(ctx context.Context, userID string) (*db.Preferences, error)
	SaveFn func(ctx context.Context, p *db.Preferences) (*db.Preferences, error)
	Saved  *db.Preferences
}

func (m *PreferencesRepository) Get(ctx context.Context, userID string) (*db.Preferences, error) {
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
