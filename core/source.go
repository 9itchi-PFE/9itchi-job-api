package core

import "context"

// JobSource is one aggregation source (official API preferred, scraping only where terms allow).
type JobSource interface {
	Name() string
	Fetch(ctx context.Context) ([]RawJob, error)
}

type RawJob struct {
	Title, Company, Location, ContractType, SourceURL, Description string
}
