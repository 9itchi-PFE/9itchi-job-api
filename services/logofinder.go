package services

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"9itchi-job-api/core"
	"9itchi-job-api/core/logos"
	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/pkg/ai"
	"9itchi-job-api/repositories"
	"9itchi-job-api/utils"
)

const (
	// defaultLogoFill and maxLogoFill bound the companies one POST /internal/logos/fill tries.
	defaultLogoFill = 20
	maxLogoFill     = 50
	// logoTryTimeout bounds the search of one company (cover, sites, icon services).
	logoTryTimeout = 2 * time.Minute
	// logoFindTimeout bounds POST /admin/logos/find, which the admin waits for.
	logoFindTimeout = 45 * time.Second
	// logoFillTimeout bounds one background batch of POST /internal/logos/fill.
	logoFillTimeout = 20 * time.Minute
	// logoClaimHold is how long a company taken by a batch waits before another batch may take it again (a search
	// that ends in an error, not a miss, keeps this turn).
	logoClaimHold = time.Hour
	// coverPages are the pages of a book whose text may name the company's site.
	coverPages = 5
	// coverPad widens the box ai-api found on a cover by 4% of the page on every side (thousandths).
	coverPad = 40
	// maxLogoChecks bounds the images ai-api checks for one domain.
	maxLogoChecks = 4
	// logoSourceAdmin is a logo uploaded by the team: never replaced by a found one.
	logoSourceAdmin = "admin"
	// maxCoverPixels refuses a rendered cover too large to decode safely (an A4 page at 110 dpi is 1.2 megapixels).
	maxCoverPixels = 4_000_000
)

// errAdminLogo means the company already has a logo an admin uploaded.
var errAdminLogo = errors.New("this company already has a logo uploaded by the team")

// errAIDown ends a search that could not check a candidate because ai-api was down: the company waits for its turn
// again instead of being counted as a miss.
var errAIDown = errors.New("ai-api could not check the logo")

// LogoAI finds a logo on a book cover and checks a found logo is the company's (pkg/ai.Client).
type LogoAI interface {
	LocateLogo(ctx context.Context, req ai.LogoLocateRequest) (*ai.LogoBox, error)
	CheckLogo(ctx context.Context, req ai.LogoCheckRequest) (bool, error)
}

// LogoSearch looks for a logo on a company's website, then on the icon services (core/logos.Finder).
type LogoSearch interface {
	Find(ctx context.Context, domain string, accept func(logos.Candidate) bool) (logos.Candidate, bool)
	GuessDomain(ctx context.Context, company string) string
}

// CoverRenderer renders the first page of a PDF as a PNG (core/logos.Mutool).
type CoverRenderer interface {
	FirstPage(ctx context.Context, pdf []byte) ([]byte, error)
}

// LogoBooks reads a book and its PDF (repositories.BookRepository).
type LogoBooks interface {
	GetByID(ctx context.Context, id string) (*db.Book, error)
	GetFile(ctx context.Context, bookID string) (*db.BookFile, error)
}

// LogoQueue queues companies for a logo search; it never waits on the network.
type LogoQueue interface {
	Enqueue(ctx context.Context, companies []string)
}

// BookLogos starts the logo search of a book's company once the book is read.
type BookLogos interface {
	BookRead(bookID string)
}

// LogoFinderService finds company logos with no admin work: the book cover, then the company's website, then the
// icon services. A logo an admin uploaded is never replaced.
type LogoFinderService interface {
	LogoQueue
	BookLogos
	// POST /internal/logos/fill: start trying the queued companies whose turn has come, one at a time, in the
	// background; started is false when a batch is already running
	StartFill(limit int) (*api.LogoFillStarted, *models.ApiError)
	// POST /admin/logos/find: try one company now
	Find(ctx context.Context, company string) (*api.LogoItem, *models.ApiError)
}

type logoFinderService struct {
	repo   repositories.LogoAutoRepository
	books  LogoBooks
	search LogoSearch
	// cover is nil when mutool is not installed: the book cover source is off.
	cover CoverRenderer
	ai    LogoAI
	// site is the registrable domain the app is served from: the links of book topics point there, never the company.
	site string
	now  func() time.Time
	// background runs work after the request returns (tests run it inline).
	background func(func(ctx context.Context))
	// filling is true while a batch runs in this instance; claimed rows keep other instances apart.
	filling atomic.Bool
}

func NewLogoFinderService(repo repositories.LogoAutoRepository, books LogoBooks, search LogoSearch, cover CoverRenderer, aiClient LogoAI, siteURL string) LogoFinderService {
	return &logoFinderService{repo: repo, books: books, search: search, cover: cover, ai: aiClient, site: siteDomain(siteURL), now: time.Now,
		background: func(fn func(ctx context.Context)) { go fn(context.Background()) }}
}

func (s *logoFinderService) Enqueue(ctx context.Context, companies []string) {
	set := map[string]string{}
	for _, c := range companies {
		c = strings.Join(strings.Fields(c), " ")
		if _, seen := set[CompanyKey(c)]; c != "" && len(c) <= 200 && !seen {
			set[CompanyKey(c)] = c
		}
	}
	if err := s.repo.Enqueue(ctx, set); err != nil {
		utils.Logger.Logger.Warnw("logo queue", "error", err)
	}
}

func (s *logoFinderService) BookRead(bookID string) {
	s.background(func(bg context.Context) {
		ctx, cancel := context.WithTimeout(bg, logoTryTimeout)
		defer cancel()
		b, err := s.books.GetByID(ctx, bookID)
		if err != nil || b == nil {
			utils.Logger.Logger.Warnw("book logo: read book", "book", bookID, "error", err)
			return
		}
		company := strings.Join(strings.Fields(b.Company), " ")
		if company == "" || len(company) > 200 {
			return
		}
		s.Enqueue(ctx, []string{company})
		if _, err := s.attempt(ctx, CompanyKey(company), company, bookID); err != nil && !errors.Is(err, errAdminLogo) {
			utils.Logger.Logger.Warnw("book logo", "book", bookID, "error", err)
		}
	})
}

func (s *logoFinderService) StartFill(limit int) (*api.LogoFillStarted, *models.ApiError) {
	if limit == 0 {
		limit = defaultLogoFill
	}
	if limit < 1 || limit > maxLogoFill {
		return nil, badRequest("limit must be between 1 and %d", maxLogoFill)
	}
	if !s.filling.CompareAndSwap(false, true) {
		return &api.LogoFillStarted{Started: false}, nil
	}
	s.background(func(bg context.Context) {
		defer s.filling.Store(false)
		ctx, cancel := context.WithTimeout(bg, logoFillTimeout)
		defer cancel()
		res, err := s.fill(ctx, limit)
		if err != nil {
			utils.Logger.Logger.Errorw("logo fill", "error", err)
			return
		}
		utils.Logger.Logger.Infow("logo fill", "tried", res.Tried, "found", res.Found)
	})
	return &api.LogoFillStarted{Started: true}, nil
}

// fill claims up to limit due companies and tries them one at a time.
func (s *logoFinderService) fill(ctx context.Context, limit int) (*api.LogoFillResponse, error) {
	due, err := s.repo.Claim(ctx, limit, logoClaimHold)
	if err != nil {
		return nil, err
	}
	out := &api.LogoFillResponse{}
	for _, a := range due {
		if ctx.Err() != nil {
			break
		}
		one, cancel := context.WithTimeout(ctx, logoTryTimeout)
		l, err := s.attempt(one, a.CompanyKey, a.Company, "")
		cancel()
		out.Tried++
		if l != nil {
			out.Found++
		}
		if err != nil && !errors.Is(err, errAdminLogo) {
			utils.Logger.Logger.Warnw("logo fill", "company", a.CompanyKey, "error", err)
		}
	}
	return out, nil
}

func (s *logoFinderService) Find(ctx context.Context, company string) (*api.LogoItem, *models.ApiError) {
	company = strings.Join(strings.Fields(company), " ")
	if company == "" || len(company) > 200 {
		return nil, badRequest("company is required (200 characters max)")
	}
	ctx, cancel := context.WithTimeout(ctx, logoFindTimeout)
	defer cancel()
	l, err := s.attempt(ctx, CompanyKey(company), company, "")
	switch {
	case errors.Is(err, errAdminLogo):
		return nil, &models.ApiError{Code: http.StatusConflict, Error: err}
	case errors.Is(err, errAIDown):
		return nil, &models.ApiError{Code: http.StatusServiceUnavailable, Error: errors.New("the AI cannot check the logo right now; try again later")}
	case err != nil:
		return nil, internalError("logo find", err)
	case l == nil:
		return nil, notFound("logo")
	}
	return &api.LogoItem{Company: l.Company, Key: l.CompanyKey, Version: l.UpdatedAt.UnixMicro(), UpdatedAt: l.UpdatedAt}, nil
}

// attempt searches one company's logo and records the outcome: found, or the logo is an admin's, it leaves the
// queue; missed, it waits its next turn (1 day, 7 days, then 30 days). A search cut short (cancelled, out of time)
// or failed is no miss: it returns the error and the company keeps the turn it had.
func (s *logoFinderService) attempt(ctx context.Context, key, company, bookID string) (*db.CompanyLogo, error) {
	l, last, err := s.search1(ctx, key, company, bookID)
	if err == nil && l == nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	// The search's own context may be spent: the outcome is recorded with a fresh one.
	rec, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	switch {
	case l != nil || errors.Is(err, errAdminLogo):
		if derr := s.repo.Done(rec, key); derr != nil {
			utils.Logger.Logger.Warnw("logo dequeue", "company", key, "error", derr)
		}
		return l, err
	case err != nil:
		return nil, err
	}
	return nil, s.repo.Missed(rec, key, company, last)
}

// domainHint is a domain the company may own; trusted when its book or its offers name it, not when guessed.
type domainHint struct {
	domain  string
	trusted bool
}

// search1 tries the book cover, then each domain hint, and saves the first logo found. last is the source tried last.
func (s *logoFinderService) search1(ctx context.Context, key, company, bookID string) (l *db.CompanyLogo, last string, err error) {
	src, err := s.repo.Source(ctx, key)
	switch {
	case err == nil && src == logoSourceAdmin:
		return nil, "", errAdminLogo
	case err != nil && !errors.Is(err, repositories.ErrNotFound):
		return nil, "", err
	}
	hints, err := s.repo.Hints(ctx, key)
	if err != nil {
		return nil, "", err
	}
	if bookID == "" {
		bookID = hints.BookID
	}
	var pdf []byte
	var text string
	if bookID != "" {
		if f, err := s.books.GetFile(ctx, bookID); err == nil && f != nil {
			pdf = f.Data
			if pages, err := core.PDFFirstPages(pdf, coverPages); err == nil {
				text = strings.Join(pages, "\n")
			}
		}
	}
	if pdf != nil && s.cover != nil {
		last = logos.SourceBookCover
		if img := s.coverLogo(ctx, company, pdf); img != nil {
			return s.save(ctx, key, company, img, logos.SourceBookCover)
		}
	}
	var domains []domainHint
	aiDown := false
	add := func(d string, trusted bool) {
		d = logos.Registrable(strings.ToLower(d))
		if !logos.ValidDomain(d) || d == s.site {
			return
		}
		for _, h := range domains {
			if h.domain == d {
				return
			}
		}
		domains = append(domains, domainHint{d, trusted})
	}
	add(logos.CompanyDomain(text, company), true)
	add(companyDomain(nil, s.offSite(hints.Links)), true)
	add(companyDomain(hints.Emails, nil), true)
	for _, h := range domains {
		if c, ok := s.search.Find(ctx, h.domain, s.checker(ctx, company, h, &last, &aiDown)); ok {
			return s.save(ctx, key, company, c.PNG, c.Source)
		}
		if ctx.Err() != nil {
			return nil, last, nil
		}
	}
	// Last resort: the obvious names (acme.tn...), kept only when their home page names the company.
	named := len(domains)
	add(s.search.GuessDomain(ctx, company), false)
	if len(domains) > named {
		h := domains[named]
		if c, ok := s.search.Find(ctx, h.domain, s.checker(ctx, company, h, &last, &aiDown)); ok {
			return s.save(ctx, key, company, c.PNG, c.Source)
		}
	}
	if aiDown {
		return nil, last, errAIDown
	}
	return nil, last, nil
}

// checker accepts an image ai-api says is the company's logo. When ai-api is down, only a domain the book or the
// offers name is trusted without the check; a guessed one is not, and *down is set so that the search is retried
// later instead of counted as a miss.
func (s *logoFinderService) checker(ctx context.Context, company string, h domainHint, last *string, down *bool) func(logos.Candidate) bool {
	checks := 0
	return func(c logos.Candidate) bool {
		*last = c.Source
		if checks >= maxLogoChecks {
			return false
		}
		checks++
		ok, err := s.ai.CheckLogo(ctx, ai.LogoCheckRequest{Company: company, Domain: h.domain, Image: ai.PNGImage(c.PNG)})
		if err != nil {
			// A search cut short is no outage: nothing unchecked is kept.
			if ctx.Err() != nil || !errors.Is(err, ai.ErrUnavailable) {
				return false
			}
			if !h.trusted {
				*down = true
			}
			return h.trusted
		}
		return ok
	}
}

// coverLogo renders the book's first page, asks ai-api where the logo is and cuts it out; nil when there is none
// or it is under logos.MinSide on its short side.
func (s *logoFinderService) coverLogo(ctx context.Context, company string, pdf []byte) []byte {
	page, err := s.cover.FirstPage(ctx, pdf)
	if err != nil {
		utils.Logger.Logger.Warnw("book cover render", "error", err)
		return nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(page))
	if err != nil || cfg.Width*cfg.Height > maxCoverPixels {
		return nil
	}
	img, err := png.Decode(bytes.NewReader(page))
	if err != nil {
		return nil
	}
	box, err := s.ai.LocateLogo(ctx, ai.LogoLocateRequest{Company: company, Image: ai.PNGImage(page)})
	if err != nil || box == nil || !box.Found {
		return nil
	}
	logo := logos.Crop(img, box.Box, coverPad)
	if !logos.Large(logo) {
		return nil
	}
	out, err := logos.EncodePNG(logo)
	if err != nil {
		return nil
	}
	return out
}

// save stores a found logo, reduced like an upload; an admin logo stays (errAdminLogo).
func (s *logoFinderService) save(ctx context.Context, key, company string, img []byte, source string) (*db.CompanyLogo, string, error) {
	small, apiErr := reducedLogo(img)
	if apiErr != nil {
		return nil, source, apiErr.Error
	}
	l, err := s.repo.SetAuto(ctx, key, company, small, source)
	if errors.Is(err, repositories.ErrConflict) {
		return nil, source, errAdminLogo
	}
	if err != nil {
		return nil, source, err
	}
	return l, source, nil
}

// queueLogos queues companies for a logo search when q is set (nil in tests that do not look at logos).
func queueLogos(ctx context.Context, q LogoQueue, companies ...string) {
	if q != nil && len(companies) > 0 {
		q.Enqueue(ctx, companies)
	}
}

// siteDomain is the registrable domain of the app's own address, or "" when it has none (localhost).
func siteDomain(siteURL string) string {
	u, err := url.Parse(strings.TrimSpace(siteURL))
	if err != nil {
		return ""
	}
	d := logos.Registrable(strings.ToLower(u.Hostname()))
	if !logos.ValidDomain(d) {
		return ""
	}
	return d
}

// offSite drops the links to the app itself (a book topic's page), so the company's own link is the one read.
func (s *logoFinderService) offSite(links []string) []string {
	if s.site == "" {
		return links
	}
	var out []string
	for _, l := range links {
		if u, err := url.Parse(strings.TrimSpace(l)); err != nil || logos.Registrable(strings.ToLower(u.Hostname())) != s.site {
			out = append(out, l)
		}
	}
	return out
}
