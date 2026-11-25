package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/models/mapping"
	"9itchi-job-api/repositories"
)

// maxBookJobs bounds the topics returned with one book.
const maxBookJobs = 100

// BookService serves PFE books: one document where a company publishes all its topics, each topic being an offer.
type BookService interface {
	// GET /books: newest books first, with their open topics and how many fit the student
	List(ctx context.Context, userID string, q api.BookListQuery) (*api.BookListResponse, *models.ApiError)
	// GET /books/:id: one book and all its topics
	Get(ctx context.Context, userID, id string) (*api.BookResponse, *models.ApiError)
	// POST /internal/books: add a book (its topics are then ingested with its id)
	Create(ctx context.Context, req api.CreateBookRequest) (*api.BookResponse, *models.ApiError)
}

type bookService struct {
	books repositories.BookRepository
	jobs  repositories.JobRepository
	prefs repositories.PreferencesRepository
	now   func() time.Time
}

func NewBookService(books repositories.BookRepository, jobs repositories.JobRepository, prefs repositories.PreferencesRepository) BookService {
	return &bookService{books: books, jobs: jobs, prefs: prefs, now: time.Now}
}

func (s *bookService) today() time.Time { return s.now().UTC().Truncate(24 * time.Hour) }

func (s *bookService) List(ctx context.Context, userID string, q api.BookListQuery) (*api.BookListResponse, *models.ApiError) {
	if !uuidRe.MatchString(userID) {
		return nil, badRequest("invalid user id")
	}
	page, size := q.Page, q.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 50 {
		size = 12
	}
	today := s.today()
	rows, total, err := s.books.List(ctx, today, size, (page-1)*size)
	if err != nil {
		return nil, internalError("list books", err)
	}
	mine, err := forYou(ctx, s.prefs, userID, today)
	if err != nil {
		return nil, internalError("for you filter", err)
	}
	fits, err := s.jobs.CountByBook(ctx, mine)
	if err != nil {
		return nil, internalError("count book jobs", err)
	}
	items := make([]api.BookResponse, 0, len(rows))
	for _, r := range rows {
		if r == nil {
			continue
		}
		b := mapping.ToBookResponse(&r.Book)
		b.OpenJobs, b.ForYou = r.OpenJobs, fits[r.ID]
		items = append(items, b)
	}
	return &api.BookListResponse{Items: items, Total: total, Page: page, PageSize: size}, nil
}

func (s *bookService) Get(ctx context.Context, userID, id string) (*api.BookResponse, *models.ApiError) {
	if !uuidRe.MatchString(userID) {
		return nil, badRequest("invalid user id")
	}
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid book id")
	}
	b, err := s.books.GetByID(ctx, strings.ToLower(id))
	// A book the team has not published yet does not exist for a student.
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && (b == nil || !bookShown(b))) {
		return nil, notFound("book")
	}
	if err != nil {
		return nil, internalError("get book", err)
	}
	hasPDF, err := s.books.HasFile(ctx, b.ID)
	if err != nil {
		return nil, internalError("book file", err)
	}
	// Every topic, closed ones included, in the book's order (by PDF page).
	rows, _, err := s.jobs.Search(ctx, db.JobFilter{BookID: b.ID, UserID: userID, Order: db.OrderBook, Limit: maxBookJobs})
	if err != nil {
		return nil, internalError("book jobs", err)
	}
	today := s.today()
	mine, err := forYou(ctx, s.prefs, userID, today)
	if err != nil {
		return nil, internalError("for you filter", err)
	}
	mine.BookID = b.ID
	_, fit, err := s.jobs.Search(ctx, mine)
	if err != nil {
		return nil, internalError("count book jobs", err)
	}
	res := mapping.ToBookResponse(b)
	res.Jobs = summaries(rows)
	res.HasPDF = hasPDF
	res.ForYou = fit
	for _, j := range rows {
		if j != nil && (j.ClosesOn == nil || !j.ClosesOn.Before(today)) {
			res.OpenJobs++
		}
	}
	return &res, nil
}

func (s *bookService) Create(ctx context.Context, req api.CreateBookRequest) (*api.BookResponse, *models.ApiError) {
	company, title := strings.TrimSpace(req.Company), strings.TrimSpace(req.Title)
	if company == "" || title == "" {
		return nil, badRequest("company and title are required")
	}
	published, err := time.Parse("2006-01-02", req.PublishedOn)
	if err != nil {
		return nil, badRequest("published_on must be YYYY-MM-DD")
	}
	b, err := s.books.Create(ctx, &db.Book{
		Company: company, Sector: trimmed(req.Sector), City: trimmed(req.City), Title: title,
		Summary: strings.TrimSpace(req.Summary), Year: req.Year, PublishedOn: published, PdfURL: trimmed(req.PdfURL), Pages: req.Pages,
	})
	if err != nil {
		return nil, internalError("create book", err)
	}
	res := mapping.ToBookResponse(b)
	return &res, nil
}

// bookShown says whether students see a book: published, or stored before books had a state.
func bookShown(b *db.Book) bool { return b.Status == "" || b.Status == db.BookPublished }

// trimmed trims an optional string; blank becomes nil.
func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}
