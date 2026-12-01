package services

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"9itchi-job-api/core"
	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/models/mapping"
	"9itchi-job-api/pkg/ai"
	"9itchi-job-api/repositories"
	"9itchi-job-api/utils"
)

const (
	// maxBookPages is the most pages a book can have (the pdf_page and pages columns stop there).
	maxBookPages = 500
	// runBytes is the text sent to ai-api in one call; maxRuns bounds the calls for one book.
	runBytes = 20000
	maxRuns  = 25
	// importTimeout bounds the reading of one book.
	importTimeout = 20 * time.Minute
	// stuckAfter is how long a reading can go on before « Réessayer » may take it over (the instance died).
	stuckAfter = importTimeout + 5*time.Minute
	// maxParallelReads is how many books are read at once: importing a batch must not send dozens of calls to
	// ai-api together. The others wait their turn, still « importing ».
	maxParallelReads = 2
	// queueWait bounds that wait; past it the book fails and can be read again with « Réessayer ».
	queueWait = importTimeout
	// maxAdminBooks bounds GET /admin/books without page (importbooks reads every book to skip those already there).
	maxAdminBooks = 2000
	// adminBooksPage is the default page size of GET /admin/books with page.
	adminBooksPage = 20
	// autoPublishTimeout bounds the automatic publishing of one book read (its skills are asked to ai-api).
	autoPublishTimeout = 10 * time.Minute
)

// BookExtractor reads a run of pages of a PFE book (pkg/ai.Client).
type BookExtractor interface {
	ExtractBook(ctx context.Context, req ai.BookRequest) (*ai.Book, error)
}

// BookAdminService is the admin's « PFE books »: a PDF is imported, ai-api proposes its topics, and the book is
// published with its complete topics (AutoPublish); an admin checks the rest. Nothing of a book reaches students before.
type BookAdminService interface {
	// GET /internal/health/books: readings that failed in the last day, or seem stuck (the watch alerts on them)
	Health(ctx context.Context) (*api.BooksHealthResponse, *models.ApiError)
	// GET /admin/books: the books of a status (all when empty), newest first, a page at a time, with the count of each
	// status
	List(ctx context.Context, q api.AdminBookListQuery) (*api.AdminBookListResponse, *models.ApiError)
	// GET /admin/books/:id: the book, its topics in every state and what they have in common
	Get(ctx context.Context, id string) (*api.AdminBookResponse, *models.ApiError)
	// POST /admin/books/import: keep the PDF and read its topics in the background (the book is « importing »)
	Import(ctx context.Context, adminID, filename string, data []byte, company string) (*api.AdminBookResponse, *models.ApiError)
	// POST /admin/books/:id/retry: read again the PDF of a book whose reading failed
	Retry(ctx context.Context, id string) (*api.AdminBookResponse, *models.ApiError)
	// PATCH /admin/books/:id: « Informations communes »
	Edit(ctx context.Context, id string, req api.EditBookRequest) (*api.AdminBookResponse, *models.ApiError)
	// POST /admin/books/:id/publish: show the book and the chosen topics to students
	Publish(ctx context.Context, adminID, id string, req api.PublishBookRequest) (*api.AdminBookResponse, *models.ApiError)
	// DELETE /admin/books/:id: drop a book in any state, with its PDF and all its topics (published ones too)
	Delete(ctx context.Context, id string) *models.ApiError
	// POST /admin/books/:id/archive: a published book and its published topics leave the students' view, nothing is lost
	Archive(ctx context.Context, id string) (*api.AdminBookResponse, *models.ApiError)
	// POST /admin/books/:id/unarchive: an archived book is published again with the topics it had published
	Unarchive(ctx context.Context, id string) (*api.AdminBookResponse, *models.ApiError)
	// GET /admin/books/:id/pdf, and GET /books/:id/pdf for students (published books only)
	File(ctx context.Context, id string, forStudent bool) (*db.BookFile, *models.ApiError)
	// AutoPublish publishes, without an admin, the publishable pending topics of a read book (after a reading, and
	// the backlog run); a draft book is published with them. bookPublished says a draft book was.
	AutoPublish(ctx context.Context, id string) (topics int, bookPublished bool, err error)
	// RetryAuto reads again a failed book and waits for the reading to end (backlog run). started is called once the
	// reading has its slot; a book that cannot be read again is an error.
	RetryAuto(ctx context.Context, id string, started func()) *models.ApiError
}

type bookAdminService struct {
	books       repositories.BookRepository
	jobs        repositories.JobRepository
	ai          BookExtractor
	logos       BookLogos
	frontendURL string
	now         func() time.Time
	// background runs work after the request returns (tests run it inline).
	background func(func(ctx context.Context))
	// slots limits the readings run at once (nil: no limit); queueWait is how long a reading waits for one.
	slots     chan struct{}
	queueWait time.Duration
	// pdfs keeps the PDFs read lately, for viewers that ask for one byte range after another.
	pdfs *pdfCache
	// auto and offers fill and publish the topics read (nil auto: nothing is published automatically).
	auto   repositories.AutoPublishRepository
	offers OfferExtractor
}

func NewBookAdminService(books repositories.BookRepository, jobs repositories.JobRepository, extractor BookExtractor, frontendURL string,
	bookLogos BookLogos, auto repositories.AutoPublishRepository, offers OfferExtractor) BookAdminService {
	return &bookAdminService{books: books, jobs: jobs, ai: extractor, logos: bookLogos, auto: auto, offers: offers,
		frontendURL: strings.TrimRight(frontendURL, "/"), now: time.Now,
		background: func(fn func(ctx context.Context)) { go fn(context.Background()) }, pdfs: newPDFCache(time.Now),
		slots: make(chan struct{}, maxParallelReads), queueWait: queueWait}
}

func (s *bookAdminService) today() time.Time { return s.now().UTC().Truncate(24 * time.Hour) }

func toAdminBook(b *db.AdminBook) api.AdminBookResponse {
	res := api.AdminBookResponse{BookResponse: mapping.ToBookResponse(&b.Book), Status: b.Status, ImportError: b.ImportError,
		FileName: b.Filename, FileSize: b.FileSize,
		Counts: api.BookTopicCounts{Pending: b.Pending, Published: b.Published, Hidden: b.Hidden, Archived: b.Archived}}
	res.HasPDF = b.Filename != nil
	return res
}

func (s *bookAdminService) List(ctx context.Context, q api.AdminBookListQuery) (*api.AdminBookListResponse, *models.ApiError) {
	page, size := 1, maxAdminBooks
	if q.Page > 0 {
		page, size = q.Page, adminBooksPage
		if q.PageSize > 0 {
			size = q.PageSize
		}
	}
	rows, total, err := s.books.AdminList(ctx, q.Status, strings.Join(strings.Fields(q.Q), " "), size, (page-1)*size)
	if err != nil {
		return nil, internalError("list admin books", err)
	}
	counts, err := s.books.AdminCounts(ctx)
	if err != nil {
		return nil, internalError("count admin books", err)
	}
	out := &api.AdminBookListResponse{Items: make([]api.AdminBookResponse, 0, len(rows)), Total: total, Page: page, PageSize: size, Counts: counts}
	for _, r := range rows {
		if r != nil {
			out.Items = append(out.Items, toAdminBook(r))
		}
	}
	return out, nil
}

func dayOrEmpty(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("2006-01-02")
}

// commonOf is what the topics still to publish agree on; a point they differ on is left empty.
func commonOf(topics []*db.BookTopic) *api.BookCommon {
	var c *api.BookCommon
	same := func(a, b *int) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }
	for _, t := range topics {
		if t == nil || t.ReviewStatus == db.ReviewPublished {
			continue
		}
		mode := ""
		if t.WorkMode != nil {
			mode = *t.WorkMode
		}
		mine := api.BookCommon{Location: t.Location, StartsOn: dayOrEmpty(t.StartsOn), ClosesOn: dayOrEmpty(t.ClosesOn),
			DurationMonths: t.DurationMonths, StipendTND: t.StipendTND, WorkMode: mode}
		if c == nil {
			c = &mine
			continue
		}
		if c.Location != mine.Location {
			c.Location = ""
		}
		if c.StartsOn != mine.StartsOn {
			c.StartsOn = ""
		}
		if c.ClosesOn != mine.ClosesOn {
			c.ClosesOn = ""
		}
		if !same(c.DurationMonths, mine.DurationMonths) {
			c.DurationMonths = nil
		}
		if !same(c.StipendTND, mine.StipendTND) {
			c.StipendTND = nil
		}
		if c.WorkMode != mine.WorkMode {
			c.WorkMode = ""
		}
	}
	return c
}

func (s *bookAdminService) Get(ctx context.Context, id string) (*api.AdminBookResponse, *models.ApiError) {
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid book id")
	}
	b, err := s.books.AdminGet(ctx, strings.ToLower(id))
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && b == nil) {
		return nil, notFound("book")
	}
	if err != nil {
		return nil, internalError("get admin book", err)
	}
	topics, err := s.books.Topics(ctx, b.ID, maxBookJobs)
	if err != nil {
		return nil, internalError("book topics", err)
	}
	res := toAdminBook(b)
	res.Topics = make([]api.BookTopicResponse, 0, len(topics))
	for _, t := range topics {
		if t == nil {
			continue
		}
		skills := t.Skills
		if skills == nil {
			skills = []string{}
		}
		res.Topics = append(res.Topics, api.BookTopicResponse{ID: t.ID, Ref: t.Ref, Title: t.Title, Topic: t.Topic, Skills: skills,
			PdfPage: t.PdfPage, ReviewStatus: t.ReviewStatus, Ready: t.SubjectLen >= minSubject && len(t.Skills) > 0, ReviewNote: t.ReviewNote})
	}
	res.Common = commonOf(topics)
	return &res, nil
}

// stem is a file name without its folder and extension, as a provisional company name.
func stem(filename string) string {
	name := filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
	name = strings.TrimSpace(strings.TrimSuffix(name, filepath.Ext(name)))
	name = strings.TrimSpace(strings.NewReplacer("_", " ", "-", " ").Replace(name))
	if name == "" || name == "." {
		return "PFE book"
	}
	return clip(name, maxCompanyLen)
}

// cleanName keeps a file name safe to store and to send back in a header.
func cleanName(filename string) string {
	name := filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' || r == '/' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." {
		name = "book.pdf"
	}
	return clip(name, 200)
}

func hasText(pages []string) bool {
	for _, p := range pages {
		if strings.TrimSpace(p) != "" {
			return true
		}
	}
	return false
}

func pagesOf(data []byte) ([]string, *models.ApiError) {
	pages, err := core.PDFPages(data, maxBookPages)
	switch {
	case errors.Is(err, core.ErrTooManyPages):
		return nil, badRequest("this PDF has more than %d pages", maxBookPages)
	case err != nil:
		return nil, badRequest("this file is not a PDF that can be read")
	case !hasText(pages):
		return nil, &models.ApiError{Code: http.StatusUnprocessableEntity, Error: errors.New("this PDF holds no text (scanned pages): its topics cannot be read")}
	}
	return pages, nil
}

func (s *bookAdminService) Import(ctx context.Context, adminID, filename string, data []byte, company string) (*api.AdminBookResponse, *models.ApiError) {
	if !uuidRe.MatchString(adminID) {
		return nil, badRequest("invalid admin id")
	}
	company = strings.TrimSpace(company)
	switch {
	case len(data) == 0:
		return nil, badRequest("file is required")
	case len(data) > api.MaxBookPDF:
		return nil, &models.ApiError{Code: http.StatusRequestEntityTooLarge, Error: errors.New("the PDF is larger than 20 MB")}
	case len(company) > maxCompanyLen:
		return nil, badRequest("company too long")
	}
	pages, apiErr := pagesOf(data)
	if apiErr != nil {
		return nil, apiErr
	}
	name := cleanName(filename)
	given := company != ""
	if !given {
		company = stem(name)
	}
	now := s.now().UTC()
	// A book published in the autumn lists the internships of the next year.
	year := now.Year()
	if now.Month() >= time.July {
		year++
	}
	n := len(pages)
	admin := strings.ToLower(adminID)
	b, err := s.books.CreateImported(ctx, &db.Book{Company: company, Title: "PFE book " + strconv.Itoa(year), Year: year, PublishedOn: s.today(),
		Pages: &n, Status: db.BookImporting, ImportedBy: &admin}, &db.BookFile{Filename: name, Size: len(data), Data: data})
	if err != nil {
		return nil, internalError("create imported book", err)
	}
	s.background(func(bg context.Context) { s.read(bg, b, pages, given, nil) })
	return s.Get(ctx, b.ID)
}

func (s *bookAdminService) Retry(ctx context.Context, id string) (*api.AdminBookResponse, *models.ApiError) {
	b, pages, given, apiErr := s.claimRetry(ctx, id)
	if apiErr != nil {
		return nil, apiErr
	}
	s.background(func(bg context.Context) { s.read(bg, b, pages, given, nil) })
	return s.Get(ctx, b.ID)
}

func (s *bookAdminService) RetryAuto(ctx context.Context, id string, started func()) *models.ApiError {
	b, pages, given, apiErr := s.claimRetry(ctx, id)
	if apiErr != nil {
		return apiErr
	}
	s.read(ctx, b, pages, given, started)
	return nil
}

// claimRetry checks that a book can be read again and puts it back to « importing ».
func (s *bookAdminService) claimRetry(ctx context.Context, id string) (*db.Book, []string, bool, *models.ApiError) {
	if !uuidRe.MatchString(id) {
		return nil, nil, false, badRequest("invalid book id")
	}
	id = strings.ToLower(id)
	b, err := s.books.GetByID(ctx, id)
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && b == nil) {
		return nil, nil, false, notFound("book")
	}
	if err != nil {
		return nil, nil, false, internalError("get book", err)
	}
	f, err := s.books.GetFile(ctx, id)
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && f == nil) {
		return nil, nil, false, notFound("pdf")
	}
	if err != nil {
		return nil, nil, false, internalError("get book file", err)
	}
	pages, apiErr := pagesOf(f.Data)
	if apiErr != nil {
		return nil, nil, false, apiErr
	}
	claimed, err := s.books.ClaimRetry(ctx, id, s.now().Add(-stuckAfter))
	if err != nil {
		return nil, nil, false, internalError("claim book", err)
	}
	if !claimed {
		return nil, nil, false, &models.ApiError{Code: http.StatusConflict, Error: errors.New("this book is being read or was already read")}
	}
	// The company stays as stored unless it is still the file's name.
	return b, pages, b.Company != stem(f.Filename), nil
}

// pageRuns groups the pages that hold text into runs of at most max bytes, in order; a page longer than that is
// cut. partial is true when the book needs more than maxRuns runs: the pages after them are not read.
func pageRuns(pages []string, max, limit int) (runs [][]ai.BookPage, partial bool) {
	var cur []ai.BookPage
	size := 0
	for i, text := range pages {
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		if len(text) > max {
			text = text[:max]
			for !utf8.ValidString(text) {
				text = text[:len(text)-1]
			}
		}
		if size+len(text) > max && len(cur) > 0 {
			if len(runs) == limit-1 {
				return append(runs, cur), true
			}
			runs, cur, size = append(runs, cur), nil, 0
		}
		cur = append(cur, ai.BookPage{Page: i + 1, Text: text})
		size += len(text)
	}
	if len(cur) > 0 {
		runs = append(runs, cur)
	}
	return runs, false
}

// read turns the pages of a book into topics to check and records how it went; it never returns an error to a caller.
// started (optional) is called once the reading has its slot. A book read as a draft is then published with its
// complete topics, after the slot is given back.
func (s *bookAdminService) read(ctx context.Context, b *db.Book, pages []string, given bool, started func()) {
	status := s.readInSlot(ctx, b, pages, given, started)
	if status == db.BookDraft {
		s.publishRead(b.ID)
	}
	if status == db.BookDraft && s.logos != nil {
		// The book names its company now: its logo is looked for (cover first) without holding the reading slot.
		s.logos.BookRead(b.ID)
	}
}

// readInSlot reads a book while holding a reading slot and returns the status it ended in.
func (s *bookAdminService) readInSlot(ctx context.Context, b *db.Book, pages []string, given bool, started func()) string {
	if s.slots != nil {
		wait := time.NewTimer(s.queueWait)
		defer wait.Stop()
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		case <-wait.C:
			s.finish(b.ID, db.BookFailed, db.BookErrAI)
			return db.BookFailed
		case <-ctx.Done():
			s.finish(b.ID, db.BookFailed, db.BookErrAI)
			return db.BookFailed
		}
		rec, done := context.WithTimeout(context.Background(), 10*time.Second)
		if err := s.books.Touch(rec, b.ID); err != nil {
			utils.Logger.Logger.Warnw("touch book import", "book", b.ID, "error", err)
		}
		done()
	}
	if started != nil {
		started()
	}
	ctx, cancel := context.WithTimeout(ctx, importTimeout)
	defer cancel()
	status, code := s.extract(ctx, b, pages, given)
	s.finish(b.ID, status, code)
	return status
}

// publishRead publishes a book just read with its complete topics. The reading's own context may be spent.
func (s *bookAdminService) publishRead(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), autoPublishTimeout)
	defer cancel()
	n, published, err := s.AutoPublish(ctx, id)
	if err != nil {
		utils.Logger.Logger.Errorw("auto-publish book", "book", id, "error", err)
		return
	}
	utils.Logger.Logger.Infow("auto-publish book", "book", id, "topics", n, "book_published", published)
}

func (s *bookAdminService) AutoPublish(ctx context.Context, id string) (int, bool, error) {
	if s.auto == nil {
		return 0, false, nil
	}
	b, err := s.books.GetByID(ctx, id)
	if err != nil || b == nil || (b.Status != db.BookDraft && b.Status != db.BookPublished) {
		return 0, false, err
	}
	pending, err := s.auto.PendingTopics(ctx, id, maxBookJobs)
	if err != nil {
		return 0, false, err
	}
	if b.Status == db.BookDraft && b.ImportError == db.BookErrPartial {
		// Only the first pages were read: an admin checks the book before anything of it is shown.
		return 0, false, s.note(ctx, pending, func(*db.Job) string { return NotePartialBook })
	}
	all, err := s.books.Topics(ctx, id, maxBookJobs)
	if err != nil {
		return 0, false, err
	}
	shared := sharedOf(all)
	if shared.Location == "" && b.City != nil {
		shared.Location = strings.TrimSpace(*b.City)
	}
	aiDown := false
	ids := []string{}
	if err := s.note(ctx, pending, publishable); err != nil {
		return 0, false, err
	}
	for _, j := range pending {
		if j == nil || publishable(j) != "" {
			continue
		}
		f := fillFor(j, shared)
		if len(j.Skills) == 0 && !aiDown {
			f.Skills, aiDown = s.skillsOf(ctx, j)
		}
		if !fillEmpty(f) {
			if err := s.auto.Fill(ctx, j.ID, f); err != nil {
				return 0, false, err
			}
		}
		ids = append(ids, j.ID)
	}
	if len(ids) == 0 {
		return 0, false, nil
	}
	// Only topics still pending are published: one an admin hid or published meanwhile is left as it is.
	if b.Status == db.BookDraft {
		n, err := s.auto.PublishBook(ctx, id, ids, s.today())
		return n, n > 0, err
	}
	n := 0
	for _, j := range ids {
		ok, err := s.auto.PublishPending(ctx, j)
		if err != nil {
			return n, false, err
		}
		if ok {
			n++
		}
	}
	return n, false, nil
}

// note records on each pending topic the note noteOf gives it ("" = none), unless it already has it.
func (s *bookAdminService) note(ctx context.Context, topics []*db.Job, noteOf func(*db.Job) string) error {
	for _, j := range topics {
		if j == nil {
			continue
		}
		if note := noteOf(j); note != "" && (j.ReviewNote == nil || *j.ReviewNote != note) {
			if err := s.auto.SetNote(ctx, j.ID, note); err != nil {
				return err
			}
		}
	}
	return nil
}

// skillsOf asks ai-api (/ai/jobs/extract) the skills a topic's title and description name. down is true when ai-api
// cannot answer: the caller stops asking for this book. The topic is published without skills either way.
func (s *bookAdminService) skillsOf(ctx context.Context, j *db.Job) (skills []string, down bool) {
	if s.offers == nil {
		return nil, true
	}
	o, err := s.offers.ExtractOffer(ctx, ai.ExtractRequest{Text: j.Title + "\n\n" + j.Description, Title: j.Title, Company: j.Company,
		Location: j.Location, Today: s.now().UTC().Format("2006-01-02")})
	if err != nil || o == nil {
		if err == nil || errors.Is(err, ai.ErrUnavailable) || ctx.Err() != nil {
			return nil, true
		}
		utils.Logger.Logger.Warnw("topic skills", "job", j.ID, "error", err)
		return nil, false
	}
	seen := map[string]bool{}
	for _, sk := range o.Skills {
		sk = strings.TrimSpace(sk)
		if sk == "" || utf8.RuneCountInString(sk) > 50 || seen[strings.ToLower(sk)] || len(skills) == maxSkills {
			continue
		}
		seen[strings.ToLower(sk)] = true
		skills = append(skills, sk)
	}
	return skills, false
}

// finish records how a reading ended. The reading's own context may be spent: it records with a fresh one.
func (s *bookAdminService) finish(id, status, code string) {
	rec, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	if err := s.books.Finish(rec, id, status, code); err != nil {
		utils.Logger.Logger.Errorw("finish book import", "book", id, "error", err)
	}
}

func optional(v string) *string {
	if v = strings.TrimSpace(v); v == "" {
		return nil
	}
	return &v
}

func (s *bookAdminService) extract(ctx context.Context, b *db.Book, pages []string, given bool) (status, code string) {
	runs, partial := pageRuns(pages, runBytes, maxRuns)
	today := s.now().UTC().Format("2006-01-02")
	meta := db.Book{}
	var topics []ai.BookTopic
	for _, run := range runs {
		req := ai.BookRequest{Pages: run, Today: today}
		if given {
			req.Company = b.Company
		}
		res, err := s.ai.ExtractBook(ctx, req)
		if err != nil || res == nil {
			// The pages are never logged, only what went wrong.
			utils.Logger.Logger.Warnw("book import: pages not read", "book", b.ID, "error", err)
			return db.BookFailed, db.BookErrAI
		}
		if meta.Company == "" {
			meta.Company = clip(strings.TrimSpace(res.Company), maxCompanyLen)
		}
		if meta.Title == "" {
			meta.Title = clip(strings.TrimSpace(res.Title), 200)
		}
		if meta.Summary == "" {
			meta.Summary = clip(strings.TrimSpace(res.Summary), 1000)
		}
		if meta.Sector == nil {
			meta.Sector = optional(clip(res.Sector, 80))
		}
		if meta.City == nil {
			meta.City = optional(clip(res.City, 80))
		}
		if meta.Year == 0 && res.Year != nil && *res.Year >= 2020 && *res.Year <= 2100 {
			meta.Year = *res.Year
		}
		topics = append(topics, res.Topics...)
	}
	company := b.Company
	if given {
		meta.Company = ""
	} else if meta.Company != "" {
		company = meta.Company
	}
	if err := s.books.SetMeta(ctx, b.ID, &meta); err != nil {
		utils.Logger.Logger.Errorw("book import: set meta", "book", b.ID, "error", err)
		return db.BookFailed, db.BookErrStorage
	}
	city := ""
	if meta.City != nil {
		city = *meta.City
	}
	stored, elsewhere := 0, 0
	seen := map[string]bool{}
	for _, t := range topics {
		key := strings.ToLower(strings.TrimSpace(t.Ref) + "|" + strings.TrimSpace(t.Title))
		if seen[key] || stored == maxBookJobs {
			continue
		}
		seen[key] = true
		item := api.IngestJobItem{Title: t.Title, Company: company, Location: firstOf(t.Location, city), ContractType: "internship",
			SourceURL: s.frontendURL + "/books/" + b.ID, Description: t.Description, StipendTND: t.StipendTND, DurationMonths: t.DurationMonths,
			WorkMode: t.WorkMode, StartsOn: t.StartsOn, ClosesOn: t.ClosesOn, Skills: t.Skills, PairOK: t.PairOK, BookID: b.ID,
			ApplyEmail: t.ApplyEmail, Ref: t.Ref, PdfPage: t.Page, Places: t.Places, Topic: t.Topic}
		if len(item.Skills) > maxSkills {
			item.Skills = item.Skills[:maxSkills]
		}
		job, _ := buildJob("book", item, s.now())
		if job == nil {
			// A topic ai-api wrote badly is left out: the admin sees the others and the PDF.
			continue
		}
		job.ReviewStatus, job.Origin = db.ReviewPending, db.OriginBook
		// An offer already known outside this book (collected, or of a book imported before) stays where it is:
		// storing it again would move it here, published or not.
		known, err := s.jobs.GetByHash(ctx, job.Hash)
		if err != nil && !errors.Is(err, repositories.ErrNotFound) {
			utils.Logger.Logger.Errorw("book import: find topic", "book", b.ID, "error", err)
			return db.BookFailed, db.BookErrStorage
		}
		if known != nil && (known.BookID == nil || *known.BookID != b.ID) {
			elsewhere++
			continue
		}
		inserted, updated, err := s.jobs.Upsert(ctx, job)
		if err != nil {
			utils.Logger.Logger.Errorw("book import: store topic", "book", b.ID, "error", err)
			return db.BookFailed, db.BookErrStorage
		}
		if inserted || updated {
			stored++
		}
	}
	switch {
	case stored == 0 && elsewhere > 0:
		return db.BookFailed, db.BookErrKnown
	case stored == 0:
		return db.BookFailed, db.BookErrNoTopics
	case partial:
		return db.BookDraft, db.BookErrPartial
	}
	return db.BookDraft, ""
}

func (s *bookAdminService) Edit(ctx context.Context, id string, req api.EditBookRequest) (*api.AdminBookResponse, *models.ApiError) {
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid book id")
	}
	company, title := strings.TrimSpace(req.Company), strings.TrimSpace(req.Title)
	if company == "" || title == "" {
		return nil, badRequest("company and title are required")
	}
	e := db.BookEdit{Company: company, Sector: trimmed(req.Sector), City: trimmed(req.City), Title: title,
		Summary: strings.TrimSpace(req.Summary), Year: req.Year}
	if c := req.Topics; c != nil {
		var err error
		if e.Common.StartsOn, err = parseDay(c.StartsOn); err != nil {
			return nil, badRequest("starts_on must be YYYY-MM-DD")
		}
		if e.Common.ClosesOn, err = parseDay(c.ClosesOn); err != nil {
			return nil, badRequest("closes_on must be YYYY-MM-DD")
		}
		mode, ok := NormalizeWorkMode(c.WorkMode)
		if !ok {
			return nil, badRequest("work_mode must be on_site, hybrid or remote")
		}
		e.Common.Location, e.Common.WorkMode = strings.TrimSpace(c.Location), mode
		e.Common.DurationMonths, e.Common.StipendTND = c.DurationMonths, c.StipendTND
	}
	id = strings.ToLower(id)
	if err := s.books.Edit(ctx, id, e); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, notFound("book")
		}
		return nil, internalError("edit book", err)
	}
	return s.Get(ctx, id)
}

func (s *bookAdminService) Publish(ctx context.Context, adminID, id string, req api.PublishBookRequest) (*api.AdminBookResponse, *models.ApiError) {
	if !uuidRe.MatchString(adminID) {
		return nil, badRequest("invalid admin id")
	}
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid book id")
	}
	ids := []string{}
	seen := map[string]bool{}
	for _, j := range req.JobIDs {
		j = strings.ToLower(strings.TrimSpace(j))
		if !uuidRe.MatchString(j) {
			return nil, badRequest("invalid job id")
		}
		if !seen[j] {
			seen[j] = true
			ids = append(ids, j)
		}
	}
	if len(ids) == 0 {
		return nil, badRequest("choose at least one topic to publish")
	}
	id = strings.ToLower(id)
	ok, err := s.books.Publish(ctx, id, ids, strings.ToLower(adminID), s.today())
	switch {
	case errors.Is(err, repositories.ErrNotFound):
		return nil, notFound("book")
	case errors.Is(err, repositories.ErrConflict):
		return nil, &models.ApiError{Code: http.StatusConflict, Error: errors.New("this book is not ready: its PDF is being read, or could not be read")}
	case err != nil:
		return nil, internalError("publish book", err)
	case !ok:
		return nil, badRequest("a topic is not a topic of this book")
	}
	return s.Get(ctx, id)
}

func (s *bookAdminService) Delete(ctx context.Context, id string) *models.ApiError {
	if !uuidRe.MatchString(id) {
		return badRequest("invalid book id")
	}
	err := s.books.Delete(ctx, strings.ToLower(id))
	if err == nil && s.pdfs != nil {
		s.pdfs.drop(strings.ToLower(id))
	}
	switch {
	case errors.Is(err, repositories.ErrNotFound):
		return notFound("book")
	case err != nil:
		return internalError("delete book", err)
	}
	return nil
}

func (s *bookAdminService) Archive(ctx context.Context, id string) (*api.AdminBookResponse, *models.ApiError) {
	return s.move(ctx, id, s.books.Archive, "only a published book can be archived")
}

func (s *bookAdminService) Unarchive(ctx context.Context, id string) (*api.AdminBookResponse, *models.ApiError) {
	return s.move(ctx, id, s.books.Unarchive, "only an archived book can be published again")
}

// move archives or restores a book with change, then returns it as it now stands.
func (s *bookAdminService) move(ctx context.Context, id string, change func(context.Context, string) error, conflict string) (*api.AdminBookResponse, *models.ApiError) {
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid book id")
	}
	id = strings.ToLower(id)
	switch err := change(ctx, id); {
	case errors.Is(err, repositories.ErrNotFound):
		return nil, notFound("book")
	case errors.Is(err, repositories.ErrConflict):
		return nil, &models.ApiError{Code: http.StatusConflict, Error: errors.New(conflict)}
	case err != nil:
		return nil, internalError("archive book", err)
	}
	return s.Get(ctx, id)
}

func (s *bookAdminService) File(ctx context.Context, id string, forStudent bool) (*db.BookFile, *models.ApiError) {
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid book id")
	}
	id = strings.ToLower(id)
	if forStudent {
		b, err := s.books.GetByID(ctx, id)
		if errors.Is(err, repositories.ErrNotFound) || (err == nil && (b == nil || !bookShown(b))) {
			return nil, notFound("book")
		}
		if err != nil {
			return nil, internalError("get book", err)
		}
	}
	if s.pdfs != nil {
		if f := s.pdfs.get(id); f != nil {
			return f, nil
		}
	}
	f, err := s.books.GetFile(ctx, id)
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && f == nil) {
		return nil, notFound("pdf")
	}
	if err != nil {
		return nil, internalError("get book file", err)
	}
	if s.pdfs != nil {
		s.pdfs.put(id, f)
	}
	return f, nil
}

// Health counts, for the watch, the books whose reading failed in the last 24 hours and those still being read
// after stuckAfter (the instance reading them died).
func (s *bookAdminService) Health(ctx context.Context) (*api.BooksHealthResponse, *models.ApiError) {
	now := s.now()
	failed, stuck, err := s.books.ImportHealth(ctx, now.Add(-24*time.Hour), now.Add(-stuckAfter))
	if err != nil {
		return nil, internalError("book import health", err)
	}
	return &api.BooksHealthResponse{FailedLast24h: failed, Stuck: stuck}, nil
}
