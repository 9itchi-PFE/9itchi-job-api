package services

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/models/mapping"
	"9itchi-job-api/pkg/ai"
	"9itchi-job-api/repositories"
)

// minSubject is the length under which a subject is not « clair » (about two sentences).
const minSubject = 120

// Review check keys, named for the admin screen.
const (
	CheckCompany  = "company_known"
	CheckDeadline = "deadline_not_passed"
	CheckSubject  = "subject_and_skills"
	CheckStart    = "start_date"
)

// ReviewService is the admin « Offres » queue: nothing reaches students without being checked here.
type ReviewService interface {
	// GET /admin/jobs: one tab of the queue and the tab counts
	List(ctx context.Context, q api.ReviewQuery) (*api.ReviewListResponse, *models.ApiError)
	// GET /admin/jobs/:id: the offer and its automatic checks
	Get(ctx context.Context, id string) (*api.ReviewJobResponse, *models.ApiError)
	// PATCH /admin/jobs/:id: « Modifier »
	Edit(ctx context.Context, id string, req api.EditJobRequest) (*api.ReviewJobResponse, *models.ApiError)
	// POST /admin/jobs/:id/publish and /hide: « Approuver et publier », « Masquer aux étudiants »
	Publish(ctx context.Context, adminID, id string) (*api.ReviewJobResponse, *models.ApiError)
	Hide(ctx context.Context, adminID, id string) (*api.ReviewJobResponse, *models.ApiError)
	// POST /admin/jobs/import: a LinkedIn post (or any offer text) pasted by an admin becomes an offer to check
	ImportPost(ctx context.Context, req api.ImportPostRequest) (*api.ReviewJobResponse, *models.ApiError)
}

type reviewService struct {
	jobs  repositories.JobRepository
	ai    OfferExtractor
	logos LogoQueue
	now   func() time.Time
}

func NewReviewService(jobs repositories.JobRepository, extractor OfferExtractor, logoQueue LogoQueue) ReviewService {
	return &reviewService{jobs: jobs, ai: extractor, logos: logoQueue, now: time.Now}
}

func (s *reviewService) today() time.Time { return s.now().UTC().Truncate(24 * time.Hour) }

// tabFilter is the filter of one review tab.
func (s *reviewService) tabFilter(tab string) db.JobFilter {
	today := s.today()
	switch tab {
	case "expired":
		return db.JobFilter{Review: db.ReviewAny, ClosedBefore: &today, Order: db.OrderClosing}
	case "hidden":
		return db.JobFilter{Review: db.ReviewHidden}
	}
	return db.JobFilter{Review: db.ReviewPending}
}

func (s *reviewService) List(ctx context.Context, q api.ReviewQuery) (*api.ReviewListResponse, *models.ApiError) {
	page, size := q.Page, q.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 30
	}
	tab := q.Tab
	if tab == "" {
		tab = "pending"
	}
	f := s.tabFilter(tab)
	f.SourceID, f.Origin = strings.ToLower(q.SourceID), q.Origin
	f.Contains = strings.Join(strings.Fields(q.Q), " ")
	f.Limit, f.Offset = size, (page-1)*size
	rows, total, err := s.jobs.Search(ctx, f)
	if err != nil {
		return nil, internalError("review list", err)
	}
	counts := map[string]int{}
	for _, t := range []string{"pending", "expired", "hidden"} {
		if t == tab {
			counts[t] = total
			continue
		}
		c := s.tabFilter(t)
		c.SourceID, c.Origin, c.Contains = f.SourceID, f.Origin, f.Contains
		if _, counts[t], err = s.jobs.Search(ctx, c); err != nil {
			return nil, internalError("review counts", err)
		}
	}
	items := make([]api.ReviewItem, 0, len(rows))
	for _, r := range rows {
		if r == nil {
			continue
		}
		var closes *string
		if r.ClosesOn != nil {
			d := r.ClosesOn.Format("2006-01-02")
			closes = &d
		}
		items = append(items, api.ReviewItem{ID: r.ID, Title: r.Title, Company: r.Company, Origin: r.Origin, ReviewStatus: r.ReviewStatus,
			ClosesOn: closes, CreatedAt: r.CreatedAt, ReviewNote: r.ReviewNote})
	}
	return &api.ReviewListResponse{Items: items, Total: total, Page: page, PageSize: size,
		Counts: api.ReviewCounts{Pending: counts["pending"], Expired: counts["expired"], Hidden: counts["hidden"]}}, nil
}

func (s *reviewService) load(ctx context.Context, id string) (*db.Job, *models.ApiError) {
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid job id")
	}
	j, err := s.jobs.GetByID(ctx, strings.ToLower(id))
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && j == nil) {
		return nil, notFound("job")
	}
	if err != nil {
		return nil, internalError("get job", err)
	}
	return j, nil
}

// checks are the automatic checks shown beside an offer.
func (s *reviewService) checks(ctx context.Context, j *db.Job) ([]api.ReviewCheck, *models.ApiError) {
	known, err := s.jobs.KnownCompanies(ctx, []string{strings.ToLower(strings.TrimSpace(j.Company))})
	if err != nil {
		return nil, internalError("known companies", err)
	}
	today := s.today()
	return []api.ReviewCheck{
		{Key: CheckCompany, OK: known[strings.ToLower(strings.TrimSpace(j.Company))]},
		{Key: CheckDeadline, OK: j.ClosesOn == nil || !j.ClosesOn.Before(today)},
		{Key: CheckSubject, OK: len([]rune(strings.TrimSpace(j.Description))) >= minSubject && len(j.Skills) > 0},
		{Key: CheckStart, OK: j.StartsOn != nil},
	}, nil
}

func (s *reviewService) respond(ctx context.Context, j *db.Job) (*api.ReviewJobResponse, *models.ApiError) {
	checks, apiErr := s.checks(ctx, j)
	if apiErr != nil {
		return nil, apiErr
	}
	return &api.ReviewJobResponse{JobResponse: *mapping.ToJobResponse(j), ReviewStatus: j.ReviewStatus, Origin: j.Origin,
		ApplyEmail: j.ApplyEmail, Checks: checks, ReviewNote: j.ReviewNote}, nil
}

func (s *reviewService) Get(ctx context.Context, id string) (*api.ReviewJobResponse, *models.ApiError) {
	j, apiErr := s.load(ctx, id)
	if apiErr != nil {
		return nil, apiErr
	}
	return s.respond(ctx, j)
}

func (s *reviewService) setReview(ctx context.Context, adminID, id, status string) (*api.ReviewJobResponse, *models.ApiError) {
	if !uuidRe.MatchString(adminID) {
		return nil, badRequest("invalid admin id")
	}
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid job id")
	}
	ok, err := s.jobs.SetReview(ctx, strings.ToLower(id), status, adminID)
	if err != nil {
		return nil, internalError("set review", err)
	}
	if !ok {
		return nil, notFound("job")
	}
	return s.Get(ctx, id)
}

func (s *reviewService) Publish(ctx context.Context, adminID, id string) (*api.ReviewJobResponse, *models.ApiError) {
	return s.setReview(ctx, adminID, id, db.ReviewPublished)
}

func (s *reviewService) Hide(ctx context.Context, adminID, id string) (*api.ReviewJobResponse, *models.ApiError) {
	return s.setReview(ctx, adminID, id, db.ReviewHidden)
}

func (s *reviewService) Edit(ctx context.Context, id string, req api.EditJobRequest) (*api.ReviewJobResponse, *models.ApiError) {
	j, apiErr := s.load(ctx, id)
	if apiErr != nil {
		return nil, apiErr
	}
	// The same checks as an ingested offer, on the edited values.
	edited, reason := buildJob(j.Source, api.IngestJobItem{
		Title: req.Title, Company: req.Company, Location: req.Location, ContractType: j.ContractType, SourceURL: j.SourceURL,
		Description: req.Description, StipendTND: req.StipendTND, DurationMonths: req.DurationMonths, WorkMode: req.WorkMode,
		StartsOn: req.StartsOn, ClosesOn: req.ClosesOn, Skills: req.Skills, PairOK: req.PairOK, ApplyEmail: req.ApplyEmail, Topic: req.Topic,
	}, s.now())
	if edited == nil {
		return nil, badRequest("%s", reason)
	}
	edited.ID = j.ID
	if err := s.jobs.Edit(ctx, edited); err != nil {
		if errors.Is(err, repositories.ErrNotFound) {
			return nil, notFound("job")
		}
		return nil, internalError("edit job", err)
	}
	return s.Get(ctx, j.ID)
}

// linkSource names where a pasted offer comes from: « linkedin » for LinkedIn, else the site's host.
func linkSource(u *url.URL) string {
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if host == "linkedin.com" || strings.HasSuffix(host, ".linkedin.com") || host == "lnkd.in" {
		return "linkedin"
	}
	return clip(host, 100)
}

func (s *reviewService) ImportPost(ctx context.Context, req api.ImportPostRequest) (*api.ReviewJobResponse, *models.ApiError) {
	u, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, badRequest("url must be an http(s) link")
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return nil, badRequest("text is empty")
	}
	offer, err := s.ai.ExtractOffer(ctx, ai.ExtractRequest{Text: text, Company: strings.TrimSpace(req.Company), Today: s.now().UTC().Format("2006-01-02")})
	if err != nil {
		if errors.Is(err, ai.ErrUnavailable) {
			return nil, &models.ApiError{Code: http.StatusServiceUnavailable, Error: errors.New("the AI cannot read this post right now; try again later")}
		}
		return nil, badRequest("the AI could not read this post")
	}
	company := firstOf(req.Company, offer.Company)
	if company == "" {
		return nil, badRequest("company not found in the post: give it")
	}
	if offer.Title == "" {
		return nil, badRequest("no offer found in the post")
	}
	desc := offer.Description
	if desc == "" {
		desc = text
	}
	item := api.IngestJobItem{Title: offer.Title, Company: company, Location: offer.Location, ContractType: "internship", SourceURL: u.String(),
		Description: desc}
	applyOffer(&item, offer)
	job, reason := buildJob(linkSource(u), item, s.now())
	if job == nil {
		return nil, badRequest("%s", reason)
	}
	job.ReviewStatus, job.Origin = db.ReviewPending, db.OriginLink
	if _, _, err := s.jobs.Upsert(ctx, job); err != nil {
		return nil, internalError("import post", err)
	}
	queueLogos(ctx, s.logos, job.Company)
	// The offer may already exist (same title, company and place): show the stored one.
	stored, err := s.jobs.GetByHash(ctx, job.Hash)
	if err != nil {
		return nil, internalError("find imported job", err)
	}
	return s.respond(ctx, stored)
}
