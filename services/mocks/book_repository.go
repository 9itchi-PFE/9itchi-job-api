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

	HasFileFn        func(ctx context.Context, bookID string) (bool, error)
	AdminListFn      func(ctx context.Context, status, search string, limit, offset int) ([]*db.AdminBook, int, error)
	AdminCountsFn    func(ctx context.Context) (map[string]int, error)
	AdminGetFn       func(ctx context.Context, id string) (*db.AdminBook, error)
	TopicsFn         func(ctx context.Context, bookID string, limit int) ([]*db.BookTopic, error)
	CreateImportedFn func(ctx context.Context, b *db.Book, f *db.BookFile) (*db.Book, error)
	GetFileFn        func(ctx context.Context, bookID string) (*db.BookFile, error)
	ClaimRetryFn     func(ctx context.Context, id string, stuckBefore time.Time) (bool, error)
	EditFn           func(ctx context.Context, id string, e db.BookEdit) error
	PublishFn        func(ctx context.Context, id string, jobIDs []string, by string, day time.Time) (bool, error)
	DeleteFn         func(ctx context.Context, id string) error
	ArchiveFn        func(ctx context.Context, id string) error
	UnarchiveFn      func(ctx context.Context, id string) error
	ImportHealthFn   func(ctx context.Context, failedSince, stuckBefore time.Time) (int, int, error)
	// Meta is what SetMeta was last given; Finished is the last (status, code) of Finish.
	Meta     *db.Book
	Finished [2]string
	MetaErr  error
	// Touched counts the readings that started (Touch).
	Touched int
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

func (m *BookRepository) HasFile(ctx context.Context, bookID string) (bool, error) {
	if m.HasFileFn == nil {
		return false, nil
	}
	return m.HasFileFn(ctx, bookID)
}

func (m *BookRepository) AdminList(ctx context.Context, status, search string, limit, offset int) ([]*db.AdminBook, int, error) {
	return m.AdminListFn(ctx, status, search, limit, offset)
}

func (m *BookRepository) AdminCounts(ctx context.Context) (map[string]int, error) {
	return m.AdminCountsFn(ctx)
}

func (m *BookRepository) AdminGet(ctx context.Context, id string) (*db.AdminBook, error) {
	return m.AdminGetFn(ctx, id)
}

func (m *BookRepository) Topics(ctx context.Context, bookID string, limit int) ([]*db.BookTopic, error) {
	if m.TopicsFn == nil {
		return nil, nil
	}
	return m.TopicsFn(ctx, bookID, limit)
}

func (m *BookRepository) CreateImported(ctx context.Context, b *db.Book, f *db.BookFile) (*db.Book, error) {
	return m.CreateImportedFn(ctx, b, f)
}

func (m *BookRepository) GetFile(ctx context.Context, bookID string) (*db.BookFile, error) {
	return m.GetFileFn(ctx, bookID)
}

func (m *BookRepository) SetMeta(_ context.Context, _ string, b *db.Book) error {
	m.Meta = b
	return m.MetaErr
}

func (m *BookRepository) Finish(_ context.Context, _, status, errCode string) error {
	m.Finished = [2]string{status, errCode}
	return nil
}

func (m *BookRepository) Touch(context.Context, string) error {
	m.Touched++
	return nil
}

func (m *BookRepository) ClaimRetry(ctx context.Context, id string, stuckBefore time.Time) (bool, error) {
	return m.ClaimRetryFn(ctx, id, stuckBefore)
}

func (m *BookRepository) Edit(ctx context.Context, id string, e db.BookEdit) error {
	return m.EditFn(ctx, id, e)
}

func (m *BookRepository) Publish(ctx context.Context, id string, jobIDs []string, by string, day time.Time) (bool, error) {
	return m.PublishFn(ctx, id, jobIDs, by, day)
}

func (m *BookRepository) Delete(ctx context.Context, id string) error {
	return m.DeleteFn(ctx, id)
}

func (m *BookRepository) Archive(ctx context.Context, id string) error {
	return m.ArchiveFn(ctx, id)
}

func (m *BookRepository) Unarchive(ctx context.Context, id string) error {
	return m.UnarchiveFn(ctx, id)
}

func (m *BookRepository) ImportHealth(ctx context.Context, failedSince, stuckBefore time.Time) (int, int, error) {
	return m.ImportHealthFn(ctx, failedSince, stuckBefore)
}
