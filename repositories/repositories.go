package repositories

import (
	"context"

	"9itchi-job-api/utils"
)

// Repositories holds every repository plus the shared Store (pool + transactions).
type Repositories struct {
	Store    *Store
	Job      JobRepository
	Prefs    PreferencesRepository
	Book     BookRepository
	Source   SourceRepository
	Alert    AlertRepository
	Erase    EraseRepository
	Logo     LogoRepository
	LogoAuto LogoAutoRepository
	Auto     AutoPublishRepository
}

// InitRepositories connects to PostgreSQL, applies migrations and builds the repositories.
func InitRepositories(ctx context.Context, config utils.AppConfig) (*Repositories, error) {
	if err := RunMigrations(ctx, config.DatabaseURL); err != nil {
		return nil, err
	}
	store, err := NewStore(ctx, config.DatabaseURL)
	if err != nil {
		return nil, err
	}
	return &Repositories{
		Store:    store,
		Job:      NewJobRepository(store),
		Prefs:    NewPreferencesRepository(store),
		Book:     NewBookRepository(store),
		Source:   NewSourceRepository(store),
		Alert:    NewAlertRepository(store),
		Erase:    NewEraseRepository(store),
		Logo:     NewLogoRepository(store),
		LogoAuto: NewLogoAutoRepository(store),
		Auto:     NewAutoPublishRepository(store),
	}, nil
}

func (r *Repositories) Close() { r.Store.Close() }
