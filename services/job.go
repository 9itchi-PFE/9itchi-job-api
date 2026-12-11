package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/models/mapping"
	"9itchi-job-api/repositories"
	"9itchi-job-api/utils"
)

const (
	defaultPageSize  = 20
	defaultExpiryDay = 60
	minExpiryDays    = 7
	maxTitleLen      = 300
	maxCompanyLen    = 200
	maxLocationLen   = 200
	maxURLLen        = 2048
	maxDescLen       = 100000
	maxStipendTND    = 100000
	maxSkills        = 30
	maxSkillLen      = 50
	maxEmailLen      = 254
	maxRefLen        = 20
)

// workModeAliases maps a normalised input to on_site|hybrid|remote (French and English).
var workModeAliases = map[string]string{
	"on_site": "on_site", "onsite": "on_site", "on_premise": "on_site", "office": "on_site",
	"sur_place": "on_site", "presentiel": "on_site", "présentiel": "on_site",
	"hybrid": "hybrid", "hybride": "hybrid",
	"remote": "remote", "a_distance": "remote", "à_distance": "remote", "distanciel": "remote", "teletravail": "remote", "télétravail": "remote",
}

// NormalizeWorkMode returns on_site|hybrid|remote, "" for an empty input, or ok=false for an unknown value.
func NormalizeWorkMode(s string) (string, bool) {
	key := strings.ToLower(strings.TrimSpace(s))
	if key == "" {
		return "", true
	}
	key = strings.NewReplacer(" ", "_", "-", "_").Replace(key)
	v, ok := workModeAliases[key]
	return v, ok
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// contractAliases maps a normalised input (lowercase, spaces/hyphens -> underscore) to a canonical contract type.
var contractAliases = map[string]string{
	"full_time":  "full_time",
	"fulltime":   "full_time",
	"cdi":        "full_time",
	"part_time":  "part_time",
	"parttime":   "part_time",
	"contract":   "contract",
	"contractor": "contract",
	"cdd":        "contract",
	"temporary":  "contract",
	"internship": "internship",
	"intern":     "internship",
	"stage":      "internship",
	"freelance":  "freelance",
	"other":      "other",
}

// NormalizeContractType returns one of full_time|part_time|contract|internship|freelance|other.
func NormalizeContractType(s string) string {
	key := strings.ToLower(strings.TrimSpace(s))
	key = strings.NewReplacer(" ", "_", "-", "_").Replace(key)
	if v, ok := contractAliases[key]; ok {
		return v
	}
	return "other"
}

// JobHash is the dedup key: sha256(lower(trim(title)) | lower(trim(company)) | lower(trim(location))).
func JobHash(title, company, location string) string {
	norm := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	sum := sha256.Sum256([]byte(norm(title) + "|" + norm(company) + "|" + norm(location)))
	return hex.EncodeToString(sum[:])
}

// JobService holds all business logic for job. Handlers stay thin.
type JobService interface {
	// GET /jobs: search with keyword/location/contract/date filters
	ListJobs(ctx context.Context, userID string, q api.ListJobsQuery) (*api.JobListResponse, *models.ApiError)
	// GET /jobs/recommended: AI-matched offers for the profile
	RecommendedJobs(ctx context.Context, userID string) (*api.JobListResponse, *models.ApiError)
	// PublicJob is a published offer for anyone with its link (no account).
	PublicJob(ctx context.Context, id string) (*api.PublicJobResponse, *models.ApiError)
	// GET /public/jobs: the published offers still open (id and last change), for the sitemap
	PublicIndex(ctx context.Context) (*api.PublicJobIndexResponse, *models.ApiError)
	// GET /public/offers: published open offers by page, optionally of one city or company, with the facets
	PublicOffers(ctx context.Context, q api.PublicOffersQuery) (*api.PublicOffersResponse, *models.ApiError)
	// GET /jobs/:id: job detail, with whether the user saved it and its PFE book
	GetJob(ctx context.Context, userID string, id string) (*api.JobResponse, *models.ApiError)
	// GET /jobs/counts: open offers, offers for the user, saved offers, offers posted today
	Counts(ctx context.Context, userID string) (*api.JobCountsResponse, *models.ApiError)
	// GET /jobs/:id/similar: open offers close to this one (shown when it is closed)
	Similar(ctx context.Context, userID, id string, limit int) (*api.JobListResponse, *models.ApiError)
	// PUT /jobs/:id/save and DELETE /jobs/:id/save: keep or forget an offer
	Save(ctx context.Context, userID, id string) *models.ApiError
	Unsave(ctx context.Context, userID, id string) *models.ApiError
	// GET /internal/jobs/:id: a published offer with the recruiter's address, for email-api
	ApplyInfo(ctx context.Context, id string) (*api.ApplyInfoResponse, *models.ApiError)
	// POST /internal/jobs/ingest: bulk upsert from scrapers with dedup
	IngestJobs(ctx context.Context, req api.IngestJobsRequest) (*api.IngestJobsResponse, *models.ApiError)
	// DELETE /internal/jobs/expired: remove expired offers (olderThanDays 0 = default 60, min 7)
	CleanupExpired(ctx context.Context, olderThanDays int) (*api.CleanupExpiredResponse, *models.ApiError)
}

// RunRecorder stores a collection or cleanup run (the « Collectes » figures).
type RunRecorder interface {
	Record(ctx context.Context, run db.Run) error
}

type jobService struct {
	repo  repositories.JobRepository
	prefs repositories.PreferencesRepository
	books repositories.BookRepository
	runs  RunRecorder
	logos LogoQueue
	now   func() time.Time
}

func NewJobService(repo repositories.JobRepository, prefs repositories.PreferencesRepository, books repositories.BookRepository, runs RunRecorder,
	logoQueue LogoQueue) JobService {
	return &jobService{repo: repo, prefs: prefs, books: books, runs: runs, logos: logoQueue, now: time.Now}
}

// tunis is the platform's time zone, for « nouveaux aujourd'hui ».
var tunis = func() *time.Location {
	if l, err := time.LoadLocation("Africa/Tunis"); err == nil {
		return l
	}
	return time.FixedZone("CET", 3600)
}()

func (s *jobService) today() time.Time { return s.now().UTC().Truncate(24 * time.Hour) }

func notFound(what string) *models.ApiError {
	return &models.ApiError{Code: 404, Error: errors.New(what + " not found")}
}

// forYou is the filter of the student's saved preferences on day today; with no preferences every open offer fits.
func forYou(ctx context.Context, prefs repositories.PreferencesRepository, userID string, today time.Time) (db.JobFilter, error) {
	p, err := prefs.Get(ctx, userID)
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && p == nil) {
		return db.JobFilter{OpenOn: &today}, nil
	}
	if err != nil {
		return db.JobFilter{}, err
	}
	a := toAPI(p).Preferences
	return Filter(a, p.StartMonth, today), nil
}

// lowerAll lower-cases, trims and drops blank skills.
func lowerAll(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func badRequest(format string, a ...any) *models.ApiError {
	return &models.ApiError{Code: 400, Error: fmt.Errorf(format, a...)}
}

func internalError(op string, err error) *models.ApiError {
	utils.Logger.Logger.Errorw(op, "error", err)
	return &models.ApiError{Code: 500, Error: errors.New("internal server error")}
}

func (s *jobService) ListJobs(ctx context.Context, userID string, q api.ListJobsQuery) (*api.JobListResponse, *models.ApiError) {
	if !uuidRe.MatchString(userID) {
		return nil, badRequest("invalid user id")
	}
	page, size := q.Page, q.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = defaultPageSize
	}
	if size > 100 {
		size = 100
	}
	today := s.today()
	f := db.JobFilter{}
	if q.Tab == "for_you" {
		var err error
		if f, err = forYou(ctx, s.prefs, userID, today); err != nil {
			return nil, internalError("for you filter", err)
		}
	}
	// Explicit filters narrow the tab further.
	f.Query = strings.TrimSpace(q.Q)
	f.Location = strings.TrimSpace(q.Location)
	f.ContractType = q.ContractType
	f.Paid = f.Paid || q.Paid
	f.Flexible = q.Flexible
	f.EasyApply = q.EasyApply
	f.PairOK = f.PairOK || q.PairOK
	if q.Topic != "" {
		f.Topics = []string{q.Topic}
	}
	if q.DurationMonths > 0 {
		f.Duration = q.DurationMonths
	}
	if q.WorkMode != "" {
		f.WorkMode = q.WorkMode
	}
	if q.StartMonth != "" {
		m, err := time.Parse("2006-01", q.StartMonth)
		if err != nil {
			return nil, badRequest("start_month must be YYYY-MM")
		}
		f.StartMonth = &m
	}
	f.BookID = strings.ToLower(q.BookID)
	f.UserID = userID
	f.SavedOnly = q.Tab == "saved"
	f.MatchSkills = lowerAll(q.Skill)
	f.Order = q.Sort
	if f.Order == "date" {
		f.Order = ""
	}
	f.Limit, f.Offset = size, (page-1)*size
	if f.ContractType != "" && NormalizeContractType(f.ContractType) != f.ContractType {
		return nil, badRequest("invalid contract_type")
	}
	if q.PostedAfter != "" {
		d, err := time.Parse("2006-01-02", q.PostedAfter)
		if err != nil {
			return nil, badRequest("posted_after must be YYYY-MM-DD")
		}
		f.PostedAfter = &d
	}
	if q.IncludeClosed {
		f.OpenOn = nil
	} else {
		f.OpenOn = &today
	}
	rows, total, err := s.repo.Search(ctx, f)
	if err != nil {
		return nil, internalError("search jobs", err)
	}
	return &api.JobListResponse{Items: summaries(rows), Total: total, Page: page, PageSize: size}, nil
}

func summaries(rows []*db.JobSummary) []api.JobSummaryResponse {
	items := make([]api.JobSummaryResponse, 0, len(rows))
	for _, r := range rows {
		if r != nil {
			items = append(items, mapping.ToJobSummaryResponse(r))
		}
	}
	return items
}

func (s *jobService) Counts(ctx context.Context, userID string) (*api.JobCountsResponse, *models.ApiError) {
	if !uuidRe.MatchString(userID) {
		return nil, badRequest("invalid user id")
	}
	today := s.today()
	mine, err := forYou(ctx, s.prefs, userID, today)
	if err != nil {
		return nil, internalError("for you filter", err)
	}
	y, m, d := s.now().In(tunis).Date()
	midnight := time.Date(y, m, d, 0, 0, 0, 0, tunis)
	filters := []db.JobFilter{
		{OpenOn: &today},
		mine,
		{OpenOn: &today, UserID: userID, SavedOnly: true},
		{OpenOn: &today, PostedAfter: &midnight},
	}
	n := make([]int, len(filters))
	for i, f := range filters {
		f.Limit = 0
		if _, n[i], err = s.repo.Search(ctx, f); err != nil {
			return nil, internalError("count jobs", err)
		}
	}
	return &api.JobCountsResponse{Open: n[0], ForYou: n[1], Saved: n[2], NewToday: n[3]}, nil
}

func (s *jobService) Similar(ctx context.Context, userID, id string, limit int) (*api.JobListResponse, *models.ApiError) {
	if !uuidRe.MatchString(userID) {
		return nil, badRequest("invalid user id")
	}
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid job id")
	}
	if limit < 1 || limit > 12 {
		limit = 3
	}
	j, err := s.repo.GetByID(ctx, id)
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && j == nil) {
		return nil, notFound("job")
	}
	if err != nil {
		return nil, internalError("get job", err)
	}
	today := s.today()
	f := db.JobFilter{ExcludeID: j.ID, OpenOn: &today, UserID: userID, MatchSkills: lowerAll(j.Skills), Order: db.OrderMatch, Limit: limit}
	if j.Topic != nil {
		f.Topics = []string{*j.Topic}
	}
	if len(j.Skills) > 0 {
		f.Skills = j.Skills
	}
	rows, total, err := s.repo.Search(ctx, f)
	if err != nil {
		return nil, internalError("similar jobs", err)
	}
	return &api.JobListResponse{Items: summaries(rows), Total: total, Page: 1, PageSize: limit}, nil
}

func (s *jobService) Save(ctx context.Context, userID, id string) *models.ApiError {
	if !uuidRe.MatchString(userID) {
		return badRequest("invalid user id")
	}
	if !uuidRe.MatchString(id) {
		return badRequest("invalid job id")
	}
	found, err := s.repo.Save(ctx, userID, strings.ToLower(id))
	if err != nil {
		return internalError("save job", err)
	}
	if !found {
		return notFound("job")
	}
	return nil
}

func (s *jobService) Unsave(ctx context.Context, userID, id string) *models.ApiError {
	if !uuidRe.MatchString(userID) {
		return badRequest("invalid user id")
	}
	if !uuidRe.MatchString(id) {
		return badRequest("invalid job id")
	}
	if err := s.repo.Unsave(ctx, userID, strings.ToLower(id)); err != nil {
		return internalError("unsave job", err)
	}
	return nil
}

// RecommendedJobs is the first page of « Pour toi »: the open offers that fit the student's saved preferences,
// closing soonest first (every open offer when no preference is saved).
func (s *jobService) RecommendedJobs(ctx context.Context, userID string) (*api.JobListResponse, *models.ApiError) {
	return s.ListJobs(ctx, userID, api.ListJobsQuery{Tab: "for_you", Sort: "closing", PageSize: recommendedSize})
}

// recommendedSize is how many offers GET /jobs/recommended returns.
const recommendedSize = 10

func (s *jobService) PublicJob(ctx context.Context, id string) (*api.PublicJobResponse, *models.ApiError) {
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid job id")
	}
	j, err := s.repo.GetByID(ctx, strings.ToLower(id))
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && j == nil) {
		return nil, notFound("job")
	}
	if err != nil {
		return nil, internalError("get job", err)
	}
	if j.ReviewStatus != "" && j.ReviewStatus != db.ReviewPublished {
		return nil, notFound("job")
	}
	full := mapping.ToJobResponse(j)
	res := &api.PublicJobResponse{ID: full.ID, Title: full.Title, Company: full.Company, Location: full.Location,
		ContractType: full.ContractType, Source: full.Source, Description: full.Description, StipendTND: full.StipendTND,
		DurationMonths: full.DurationMonths, WorkMode: full.WorkMode, ClosesOn: full.ClosesOn, StartsOn: full.StartsOn,
		Skills: full.Skills, PairOK: full.PairOK, EasyApply: full.EasyApply, Topic: full.Topic,
		Closed: j.ClosesOn != nil && j.ClosesOn.Before(s.today()), PostedAt: j.PostedAt, City: cityOf(full.Location),
		CountryCode: countryCodeOf(full.Location)}
	if j.BookID != nil {
		b, err := s.books.GetByID(ctx, *j.BookID)
		switch {
		case errors.Is(err, repositories.ErrNotFound) || (err == nil && (b == nil || !bookShown(b))):
		case err != nil:
			return nil, internalError("get book", err)
		default:
			res.BookCompany, res.BookTitle = b.Company, b.Title
			res.BookID, res.PdfPage = j.BookID, j.PdfPage
		}
	}
	return res, nil
}

func (s *jobService) GetJob(ctx context.Context, userID string, id string) (*api.JobResponse, *models.ApiError) {
	if !uuidRe.MatchString(userID) {
		return nil, badRequest("invalid user id")
	}
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid job id")
	}
	j, err := s.repo.GetByID(ctx, id)
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && j == nil) {
		return nil, notFound("job")
	}
	if err != nil {
		return nil, internalError("get job", err)
	}
	if j.ReviewStatus != "" && j.ReviewStatus != db.ReviewPublished {
		return nil, notFound("job")
	}
	res := mapping.ToJobResponse(j)
	var emails []string
	if j.ApplyEmail != nil {
		emails = []string{*j.ApplyEmail}
	}
	res.CompanyDomain = companyDomainFor(j.Company, emails, []string{j.SourceURL})
	if res.Saved, err = s.repo.IsSaved(ctx, userID, j.ID); err != nil {
		return nil, internalError("is saved", err)
	}
	if j.BookID != nil {
		b, err := s.books.GetByID(ctx, *j.BookID)
		switch {
		case errors.Is(err, repositories.ErrNotFound) || (err == nil && (b == nil || !bookShown(b))):
			// No book, or one the team has not published yet: the offer is shown without it.
		case err != nil:
			return nil, internalError("get book", err)
		default:
			today := s.today()
			_, open, err := s.repo.Search(ctx, db.JobFilter{BookID: b.ID, OpenOn: &today})
			if err != nil {
				return nil, internalError("count book jobs", err)
			}
			res.Book = &api.BookBrief{ID: b.ID, Company: b.Company, Sector: b.Sector, Title: b.Title, Year: b.Year, OpenJobs: open}
		}
	}
	return res, nil
}

func (s *jobService) ApplyInfo(ctx context.Context, id string) (*api.ApplyInfoResponse, *models.ApiError) {
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid job id")
	}
	j, err := s.repo.GetByID(ctx, id)
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && j == nil) {
		return nil, notFound("job")
	}
	if err != nil {
		return nil, internalError("get job", err)
	}
	// An offer the admin has not published does not exist for students, so nobody can apply to it.
	if j.ReviewStatus != "" && j.ReviewStatus != db.ReviewPublished {
		return nil, notFound("job")
	}
	res := &api.ApplyInfoResponse{ID: j.ID, Title: j.Title, Company: j.Company, Location: j.Location, Description: j.Description, Open: true}
	if j.ApplyEmail != nil {
		res.ApplyEmail = *j.ApplyEmail
	}
	if j.ClosesOn != nil {
		res.ClosesOn = j.ClosesOn.Format("2006-01-02")
		res.Open = !j.ClosesOn.Before(s.today())
	}
	return res, nil
}

// validateIngestItem returns the db row for a valid item or the rejection reason.
func (s *jobService) validateIngestItem(source string, it api.IngestJobItem) (*db.Job, string) {
	return buildJob(source, it, s.now())
}

// buildJob checks one offer and returns its row, or why it is rejected. Dates in the future become now.
func buildJob(source string, it api.IngestJobItem, now time.Time) (*db.Job, string) {
	title := strings.TrimSpace(it.Title)
	company := strings.TrimSpace(it.Company)
	location := strings.TrimSpace(it.Location)
	switch {
	case title == "":
		return nil, "title is required"
	case company == "":
		return nil, "company is required"
	case len(title) > maxTitleLen:
		return nil, "title too long"
	case len(company) > maxCompanyLen:
		return nil, "company too long"
	case len(location) > maxLocationLen:
		return nil, "location too long"
	case len(it.Description) > maxDescLen:
		return nil, "description too long"
	}
	srcURL := strings.TrimSpace(it.SourceURL)
	u, err := url.Parse(srcURL)
	if srcURL == "" || len(srcURL) > maxURLLen || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, "source_url must be a valid http(s) URL"
	}
	postedAt := now
	if p := strings.TrimSpace(it.PostedAt); p != "" {
		t, err := time.Parse(time.RFC3339, p)
		if err != nil {
			t, err = time.Parse("2006-01-02", p)
		}
		if err != nil {
			return nil, "posted_at must be RFC3339 or YYYY-MM-DD"
		}
		if t.After(now) {
			t = now
		}
		postedAt = t
	}
	job := &db.Job{
		Title:        title,
		Company:      company,
		Location:     location,
		ContractType: NormalizeContractType(it.ContractType),
		SourceURL:    srcURL,
		Source:       source,
		Description:  strings.TrimSpace(it.Description),
		PostedAt:     postedAt.UTC(),
		Hash:         JobHash(title, company, location),
	}
	if reason := applyPFEFields(job, it); reason != "" {
		return nil, reason
	}
	return job, ""
}

// applyPFEFields validates the optional PFE fields of an ingested item and copies them onto job.
func applyPFEFields(job *db.Job, it api.IngestJobItem) string {
	if it.StipendTND != nil {
		if *it.StipendTND < 0 || *it.StipendTND > maxStipendTND {
			return "stipend_tnd must be between 0 and 100000"
		}
		v := *it.StipendTND
		job.StipendTND = &v
	}
	if it.DurationMonths != nil {
		if *it.DurationMonths < 1 || *it.DurationMonths > 12 {
			return "duration_months must be between 1 and 12"
		}
		v := *it.DurationMonths
		job.DurationMonths = &v
	}
	mode, ok := NormalizeWorkMode(it.WorkMode)
	if !ok {
		return "work_mode must be on_site, hybrid or remote"
	}
	if mode != "" {
		job.WorkMode = &mode
	}
	var err error
	if job.StartsOn, err = parseDay(it.StartsOn); err != nil {
		return "starts_on must be YYYY-MM-DD"
	}
	if job.ClosesOn, err = parseDay(it.ClosesOn); err != nil {
		return "closes_on must be YYYY-MM-DD"
	}
	if len(it.Skills) > maxSkills {
		return "too many skills (max 30)"
	}
	seen := map[string]bool{}
	job.Skills = []string{}
	for _, sk := range it.Skills {
		sk = strings.TrimSpace(sk)
		if sk == "" || seen[strings.ToLower(sk)] {
			continue
		}
		if len([]rune(sk)) > maxSkillLen {
			return "skill too long (max 50 characters)"
		}
		seen[strings.ToLower(sk)] = true
		job.Skills = append(job.Skills, sk)
	}
	job.PairOK = it.PairOK
	if id := strings.TrimSpace(it.BookID); id != "" {
		if !uuidRe.MatchString(id) {
			return "book_id must be a uuid"
		}
		id = strings.ToLower(id)
		job.BookID = &id
	}
	if r := strings.TrimSpace(it.Ref); r != "" {
		if len([]rune(r)) > maxRefLen {
			return "ref too long (max 20 characters)"
		}
		job.Ref = &r
	}
	if it.PdfPage != nil {
		if *it.PdfPage < 1 || *it.PdfPage > 500 {
			return "pdf_page must be between 1 and 500"
		}
		v := *it.PdfPage
		job.PdfPage = &v
	}
	if it.Places != nil {
		if *it.Places < 1 || *it.Places > 50 {
			return "places must be between 1 and 50"
		}
		v := *it.Places
		job.Places = &v
	}
	if t := strings.TrimSpace(it.Topic); t != "" {
		if !slices.Contains(api.Topics, t) {
			return "topic must be one of embedded, web, mobile, data, cloud, security, networks"
		}
		job.Topic = &t
	}
	if e := strings.TrimSpace(it.ApplyEmail); e != "" {
		addr, err := mail.ParseAddress(e)
		if err != nil || addr.Address != e || len(e) > maxEmailLen {
			return "apply_email must be a plain email address"
		}
		job.ApplyEmail = &e
	}
	return ""
}

// parseDay parses an optional YYYY-MM-DD date ("" = nil).
func parseDay(s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *jobService) IngestJobs(ctx context.Context, req api.IngestJobsRequest) (*api.IngestJobsResponse, *models.ApiError) {
	source := strings.TrimSpace(req.Source)
	if source == "" {
		return nil, badRequest("source is required")
	}
	if len(req.Jobs) > 500 {
		return nil, badRequest("max 500 jobs per call")
	}
	res := &api.IngestJobsResponse{Received: len(req.Jobs), Errors: []api.IngestError{}}
	var bookIDs []string
	for _, it := range req.Jobs {
		if id := strings.ToLower(strings.TrimSpace(it.BookID)); uuidRe.MatchString(id) && !slices.Contains(bookIDs, id) {
			bookIDs = append(bookIDs, id)
		}
	}
	var newCompanies []string
	books, err := s.books.Existing(ctx, bookIDs)
	if err != nil {
		return nil, internalError("check books", err)
	}
	for i, it := range req.Jobs {
		job, reason := s.validateIngestItem(source, it)
		if job != nil && job.BookID != nil && !books[*job.BookID] {
			job, reason = nil, "book_id is not a known PFE book"
		}
		if job != nil {
			job.ReviewStatus = db.ReviewPending
			if req.Publish {
				job.ReviewStatus = db.ReviewPublished
			}
			job.Origin = db.OriginFeed
			if job.BookID != nil {
				job.Origin = db.OriginBook
			}
		}
		if job == nil {
			res.Rejected++
			res.Errors = append(res.Errors, api.IngestError{Index: i, Reason: reason})
			continue
		}
		inserted, updated, err := s.repo.Upsert(ctx, job)
		if err != nil {
			utils.Logger.Logger.Errorw("upsert job", "index", i, "error", err)
			res.Rejected++
			res.Errors = append(res.Errors, api.IngestError{Index: i, Reason: "storage error"})
			continue
		}
		if inserted {
			newCompanies = append(newCompanies, job.Company)
			res.Inserted++
		} else if updated {
			res.Updated++
		}
	}
	// Companies of new offers are queued for a logo search (POST /internal/logos/fill); nothing waits for it.
	queueLogos(ctx, s.logos, newCompanies...)
	return res, nil
}

func (s *jobService) CleanupExpired(ctx context.Context, olderThanDays int) (*api.CleanupExpiredResponse, *models.ApiError) {
	if olderThanDays == 0 {
		olderThanDays = defaultExpiryDay
	}
	if olderThanDays < minExpiryDays {
		return nil, badRequest("older_than_days must be at least %d", minExpiryDays)
	}
	cutoff := s.now().AddDate(0, 0, -olderThanDays)
	n, err := s.repo.DeleteOlderThan(ctx, cutoff)
	if err != nil {
		return nil, internalError("cleanup expired jobs", err)
	}
	if s.runs != nil {
		if err := s.runs.Record(ctx, db.Run{Kind: "cleanup", Removed: int(n)}); err != nil {
			utils.Logger.Logger.Warnw("record cleanup run", "error", err)
		}
	}
	return &api.CleanupExpiredResponse{Deleted: n}, nil
}

// publicIndexMax bounds GET /public/jobs (a sitemap file takes 50 000 URLs; far more than the board holds).
const publicIndexMax = 5000

func (s *jobService) PublicIndex(ctx context.Context) (*api.PublicJobIndexResponse, *models.ApiError) {
	rows, err := s.repo.PublicIndex(ctx, s.today(), publicIndexMax)
	if err != nil {
		return nil, internalError("public job index", err)
	}
	out := &api.PublicJobIndexResponse{Items: make([]api.PublicJobIndexItem, 0, len(rows))}
	for _, r := range rows {
		out.Items = append(out.Items, api.PublicJobIndexItem{ID: r.ID, UpdatedAt: r.UpdatedAt})
	}
	return out, nil
}
