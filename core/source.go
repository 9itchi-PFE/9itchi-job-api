package core

import (
	"context"
	"sync"
)

// JobSource is one aggregation source (official API preferred, scraping only where terms allow).
type JobSource interface {
	Name() string
	Fetch(ctx context.Context) ([]RawJob, error)
}

type RawJob struct {
	Title, Company, Location, ContractType, SourceURL, Description string
}

// SourceRegistry maps source names to implementations. No source is implemented yet.
type SourceRegistry struct {
	mu      sync.RWMutex
	sources map[string]JobSource
}

func NewSourceRegistry() *SourceRegistry {
	return &SourceRegistry{sources: map[string]JobSource{}}
}

// Register adds or replaces a source under its Name().
func (r *SourceRegistry) Register(s JobSource) {
	if s == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sources[s.Name()] = s
}

// Get returns the source registered under name.
func (r *SourceRegistry) Get(name string) (JobSource, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.sources[name]
	return s, ok
}
