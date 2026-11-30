package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"9itchi-job-api/models"
	"9itchi-job-api/models/db"
	"9itchi-job-api/repositories"
)

// previewW and previewH bound a book page drawn for someone without an account (about 24 dpi for an A4 page):
// enough to see its shape (headings, blocks, a figure), too small to read its text. The client blurs it too.
const (
	previewW = 200
	previewH = 280
)

// previewCacheMax is how many drawn pages are kept in memory (each a few kilobytes); previewDrawers how many pages
// are drawn at once (a public route must not let anyone fill the CPU).
const (
	previewCacheMax = 300
	previewDrawers  = 2
)

// PageRenderer draws one page of a PDF as a PNG that fits in w x h pixels (core/logos.Mutool).
type PageRenderer interface {
	Fit(ctx context.Context, pdf []byte, page, w, h int) ([]byte, error)
}

// PreviewJobs reads an offer (repositories.JobRepository).
type PreviewJobs interface {
	GetByID(ctx context.Context, id string) (*db.Job, error)
}

// PreviewBooks reads a book and its PDF (repositories.BookRepository).
type PreviewBooks interface {
	GetByID(ctx context.Context, id string) (*db.Book, error)
	GetFile(ctx context.Context, bookID string) (*db.BookFile, error)
}

// BookPreviewService serves GET /public/jobs/:id/page: the page of its PFE book a published topic was read from,
// drawn too small to read, for the shared offer page (« Crée ton compte pour la lire »).
type BookPreviewService interface {
	Page(ctx context.Context, jobID string) ([]byte, *models.ApiError)
}

type bookPreviewService struct {
	jobs   PreviewJobs
	books  PreviewBooks
	render PageRenderer

	slots chan struct{}
	mu    sync.Mutex
	cache map[string][]byte
	order []string
}

// NewBookPreviewService builds the service; a nil render (no mutool) answers 503.
func NewBookPreviewService(jobs PreviewJobs, books PreviewBooks, render PageRenderer) BookPreviewService {
	return &bookPreviewService{jobs: jobs, books: books, render: render, cache: map[string][]byte{},
		slots: make(chan struct{}, previewDrawers)}
}

func (s *bookPreviewService) Page(ctx context.Context, jobID string) ([]byte, *models.ApiError) {
	if !uuidRe.MatchString(strings.ToLower(jobID)) {
		return nil, notFound("page")
	}
	j, err := s.jobs.GetByID(ctx, strings.ToLower(jobID))
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && j == nil) {
		return nil, notFound("page")
	}
	if err != nil {
		return nil, internalError("get job", err)
	}
	if (j.ReviewStatus != "" && j.ReviewStatus != db.ReviewPublished) || j.BookID == nil || j.PdfPage == nil || *j.PdfPage < 1 {
		return nil, notFound("page")
	}
	key := fmt.Sprintf("%s/%d", *j.BookID, *j.PdfPage)
	if png := s.cached(key); png != nil {
		return png, nil
	}
	b, err := s.books.GetByID(ctx, *j.BookID)
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && (b == nil || !bookShown(b))) {
		return nil, notFound("page")
	}
	if err != nil {
		return nil, internalError("get book", err)
	}
	if s.render == nil {
		return nil, &models.ApiError{Code: 503, Error: errors.New("page preview unavailable")}
	}
	f, err := s.books.GetFile(ctx, b.ID)
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && (f == nil || len(f.Data) == 0)) {
		return nil, notFound("page")
	}
	if err != nil {
		return nil, internalError("get book file", err)
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return nil, &models.ApiError{Code: 503, Error: errors.New("page preview unavailable")}
	}
	png, err := s.render.Fit(ctx, f.Data, *j.PdfPage, previewW, previewH)
	if err != nil || len(png) == 0 {
		return nil, internalError("draw book page", err)
	}
	s.keep(key, png)
	return png, nil
}

func (s *bookPreviewService) cached(key string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cache[key]
}

// keep stores a drawn page, dropping the oldest beyond previewCacheMax.
func (s *bookPreviewService) keep(key string, png []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.cache[key]; ok {
		return
	}
	s.cache[key] = png
	s.order = append(s.order, key)
	if len(s.order) > previewCacheMax {
		delete(s.cache, s.order[0])
		s.order = s.order[1:]
	}
}
