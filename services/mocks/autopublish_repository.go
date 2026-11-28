package mocks

import (
	"context"

	"9itchi-job-api/models/db"
)

// AutoPublishRepository is a func-field fake; a nil Fn returns nothing. Fills, Notes and Retried record the writes.
type AutoPublishRepository struct {
	TryLockFn              func(ctx context.Context) (func(), bool, error)
	PendingTopicsFn        func(ctx context.Context, bookID string, limit int) ([]*db.Job, error)
	DraftBooksFn           func(ctx context.Context, limit int) ([]string, error)
	PublishedWithPendingFn func(ctx context.Context, limit int) ([]string, error)
	FailedBooksFn          func(ctx context.Context, limit int) ([]string, error)
	PendingOffersFn        func(ctx context.Context, limit int) ([]*db.Job, error)
	CountPendingTopicsFn   func(ctx context.Context) (int, error)
	FillErr, NoteErr       error

	Fills   map[string]db.JobFill
	Notes   map[string]string
	Retried map[string]bool
}

func (m *AutoPublishRepository) TryLock(ctx context.Context) (func(), bool, error) {
	if m.TryLockFn == nil {
		return func() {}, true, nil
	}
	return m.TryLockFn(ctx)
}

func (m *AutoPublishRepository) PendingTopics(ctx context.Context, bookID string, limit int) ([]*db.Job, error) {
	if m.PendingTopicsFn == nil {
		return nil, nil
	}
	return m.PendingTopicsFn(ctx, bookID, limit)
}

func (m *AutoPublishRepository) DraftBooks(ctx context.Context, limit int) ([]string, error) {
	if m.DraftBooksFn == nil {
		return nil, nil
	}
	return m.DraftBooksFn(ctx, limit)
}

func (m *AutoPublishRepository) PublishedWithPending(ctx context.Context, limit int) ([]string, error) {
	if m.PublishedWithPendingFn == nil {
		return nil, nil
	}
	return m.PublishedWithPendingFn(ctx, limit)
}

func (m *AutoPublishRepository) FailedBooks(ctx context.Context, limit int) ([]string, error) {
	if m.FailedBooksFn == nil {
		return nil, nil
	}
	return m.FailedBooksFn(ctx, limit)
}

// MarkRetried claims a book once, like the UPDATE ... WHERE auto_retried_at IS NULL it stands for.
func (m *AutoPublishRepository) MarkRetried(_ context.Context, bookID string) (bool, error) {
	if m.Retried == nil {
		m.Retried = map[string]bool{}
	}
	if m.Retried[bookID] {
		return false, nil
	}
	m.Retried[bookID] = true
	return true, nil
}

func (m *AutoPublishRepository) PendingOffers(ctx context.Context, limit int) ([]*db.Job, error) {
	if m.PendingOffersFn == nil {
		return nil, nil
	}
	return m.PendingOffersFn(ctx, limit)
}

func (m *AutoPublishRepository) CountPendingTopics(ctx context.Context) (int, error) {
	if m.CountPendingTopicsFn == nil {
		return 0, nil
	}
	return m.CountPendingTopicsFn(ctx)
}

func (m *AutoPublishRepository) Fill(_ context.Context, jobID string, f db.JobFill) error {
	if m.Fills == nil {
		m.Fills = map[string]db.JobFill{}
	}
	m.Fills[jobID] = f
	return m.FillErr
}

func (m *AutoPublishRepository) SetNote(_ context.Context, jobID, note string) error {
	if m.Notes == nil {
		m.Notes = map[string]string{}
	}
	m.Notes[jobID] = note
	return m.NoteErr
}
