package mocks

import (
	"context"
	"time"

	"9itchi-job-api/models/db"
)

// BookRepository is a hand-written mock of repositories.BookRepository.
type BookRepository struct {
	CreateFn   func(ctx context.Context, b *db.Book) (*db.Book, error)
	GetByIDFn  func(ctx context.Context, id string) (*db.Book, error)
	ListFn     func(ctx context.Context, openOn time.Time, limit, offset int) ([]*db.BookSummary, int, error)
	ExistingFn func(ctx context.Context, ids []string) (map[string]bool, error)
	Created    *db.Book
}

func (m *BookRepository) Create(ctx context.Context, b *db.Book) (*db.Book, error) {
	m.Created = b
	return m.CreateFn(ctx, b)
}

func (m *BookRepository) GetByID(ctx context.Context, id string) (*db.Book, error) {
	return m.GetByIDFn(ctx, id)
}

func (m *BookRepository) List(ctx context.Context, openOn time.Time, limit, offset int) ([]*db.BookSummary, int, error) {
	return m.ListFn(ctx, openOn, limit, offset)
}

func (m *BookRepository) Existing(ctx context.Context, ids []string) (map[string]bool, error) {
	if m.ExistingFn == nil {
		return map[string]bool{}, nil
	}
	return m.ExistingFn(ctx, ids)
}
