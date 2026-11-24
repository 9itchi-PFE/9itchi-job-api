package services

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"9itchi-job-api/core/feeds"
	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/pkg/ai"
	"9itchi-job-api/repositories"
	"9itchi-job-api/utils"
)

const (
	// maxExtract bounds the offers sent to ai-api in one run (cost); the rest wait for the next run.
	maxExtract = 60
	// runTimeout bounds one source's collection.
	runTimeout   = 15 * time.Minute
	defaultEvery = 24
)

// internshipRe spots an internship in a title or the start of a text, before any AI call.
var internshipRe = regexp.MustCompile(`(?i)\b(pfe|stages?|stagiaires?|intern(s|ship|ships)?|fin d['’ ]?[ée]tudes?|end[- ]of[- ]stud(y|ies)|final[- ]year|graduation project|projet de fin)\b`)

// PostingReader reads a source's postings (core/feeds.Reader).
type PostingReader interface {
	Read(ctx context.Context, kind, board, careersURL string, places []string) ([]feeds.Posting, error)
}

// OfferExtractor reads one offer's fields (pkg/ai.Client).
type OfferExtractor interface {
	ExtractOffer(ctx context.Context, req ai.ExtractRequest) (*ai.Offer, error)
}

// CollectService manages the careers pages read by the collector (« Collectes ») and runs the collection.
type CollectService interface {
	// GET /admin/sources: every source and the screen's figures
	ListSources(ctx context.Context) (*api.SourcesResponse, *models.ApiError)
	// POST /admin/sources
	CreateSource(ctx context.Context, req api.SourceRequest) (*api.SourceResponse, *models.ApiError)
	// PATCH /admin/sources/:id
	UpdateSource(ctx context.Context, id string, req api.SourceRequest) (*api.SourceResponse, *models.ApiError)
	// DELETE /admin/sources/:id
	DeleteSource(ctx context.Context, id string) *models.ApiError
	// POST /admin/sources/:id/run: start a run now (in the background); 409 when it is already running
	RunSource(ctx context.Context, id string) (*api.SourceResponse, *models.ApiError)
	// POST /internal/sources/run-due: start every source whose last run is older than its frequency
	RunDue(ctx context.Context) (*api.RunDueResponse, *models.ApiError)
}

type collectService struct {
	sources repositories.SourceRepository
	jobs    repositories.JobRepository
	reader  PostingReader
	ai      OfferExtractor
	now     func() time.Time
	// background runs work after the request returns (tests run it inline).
	background func(func(ctx context.Context))
}

func NewCollectService(sources repositories.SourceRepository, jobs repositories.JobRepository, reader PostingReader, extractor OfferExtractor) CollectService {
	return &collectService{sources: sources, jobs: jobs, reader: reader, ai: extractor, now: time.Now, background: func(fn func(ctx context.Context)) {
		go fn(context.Background())
	}}
}

func toSource(s *db.Source) api.SourceResponse {
	places := s.Places
	if places == nil {
		places = []string{}
	}
	return api.SourceResponse{ID: s.ID, Company: s.Company, CareersURL: s.CareersURL, Kind: s.Kind, Board: s.Board, Places: places,
		EveryHours: s.EveryHours, Enabled: s.Enabled, State: s.State, LastRunAt: s.LastRunAt, LastFound: s.LastFound, LastNew: s.LastNew,
		LastError: s.LastError, Note: s.Note}
}

func (s *collectService) ListSources(ctx context.Context) (*api.SourcesResponse, *models.ApiError) {
	rows, err := s.sources.List(ctx)
	if err != nil {
		return nil, internalError("list sources", err)
	}
	now := s.now().UTC()
	st, err := s.jobs.Stats(ctx, now.Add(-24*time.Hour), now.Truncate(24*time.Hour))
	if err != nil {
		return nil, internalError("collect stats", err)
	}
	out := &api.SourcesResponse{Items: make([]api.SourceResponse, 0, len(rows)), Stats: api.CollectStats{
		Online: st.Online, OnlineFromBook: st.OnlineFromBook, New24h: st.New24h, Duplicates24h: st.Duplicates24h, Expired24h: st.Expired, Pending: st.Pending,
	}}
	for _, r := range rows {
		if r != nil {
			out.Items = append(out.Items, toSource(r))
		}
	}
	return out, nil
}

// sourceFromRequest checks a source; the kind and board come from the URL unless given.
func sourceFromRequest(req api.SourceRequest) (*db.Source, *models.ApiError) {
	company := strings.TrimSpace(req.Company)
	raw := strings.TrimSpace(req.CareersURL)
	u, err := url.Parse(raw)
	if company == "" || err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, badRequest("company and an http(s) careers_url are required")
	}
	kind, board := feeds.Detect(raw)
	if req.Kind != "" && req.Kind != kind {
		kind, board = req.Kind, strings.TrimSpace(req.Board)
	}
	if b := strings.TrimSpace(req.Board); b != "" {
		board = b
	}
	if kind != feeds.Page && board == "" {
		return nil, badRequest("board is required for kind %s", kind)
	}
	every := req.EveryHours
	if every == 0 {
		every = defaultEvery
	}
	enabled := req.Enabled == nil || *req.Enabled
	return &db.Source{Company: company, CareersURL: raw, Kind: kind, Board: board, Places: clean(req.Places), EveryHours: every,
		Enabled: enabled, Note: strings.TrimSpace(req.Note)}, nil
}

func (s *collectService) CreateSource(ctx context.Context, req api.SourceRequest) (*api.SourceResponse, *models.ApiError) {
	src, apiErr := sourceFromRequest(req)
	if apiErr != nil {
		return nil, apiErr
	}
	out, err := s.sources.Create(ctx, src)
	if errors.Is(err, repositories.ErrConflict) {
		return nil, &models.ApiError{Code: http.StatusConflict, Error: errors.New("this careers page is already a source")}
	}
	if err != nil {
		return nil, internalError("create source", err)
	}
	res := toSource(out)
	return &res, nil
}

func (s *collectService) UpdateSource(ctx context.Context, id string, req api.SourceRequest) (*api.SourceResponse, *models.ApiError) {
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid source id")
	}
	src, apiErr := sourceFromRequest(req)
	if apiErr != nil {
		return nil, apiErr
	}
	src.ID = id
	out, err := s.sources.Update(ctx, src)
	switch {
	case errors.Is(err, repositories.ErrNotFound):
		return nil, notFound("source")
	case errors.Is(err, repositories.ErrConflict):
		return nil, &models.ApiError{Code: http.StatusConflict, Error: errors.New("this careers page is already a source")}
	case err != nil:
		return nil, internalError("update source", err)
	}
	res := toSource(out)
	return &res, nil
}

func (s *collectService) DeleteSource(ctx context.Context, id string) *models.ApiError {
	if !uuidRe.MatchString(id) {
		return badRequest("invalid source id")
	}
	err := s.sources.Delete(ctx, id)
	if errors.Is(err, repositories.ErrNotFound) {
		return notFound("source")
	}
	if err != nil {
		return internalError("delete source", err)
	}
	return nil
}

func (s *collectService) RunSource(ctx context.Context, id string) (*api.SourceResponse, *models.ApiError) {
	if !uuidRe.MatchString(id) {
		return nil, badRequest("invalid source id")
	}
	src, err := s.sources.GetByID(ctx, id)
	if errors.Is(err, repositories.ErrNotFound) || (err == nil && src == nil) {
		return nil, notFound("source")
	}
	if err != nil {
		return nil, internalError("get source", err)
	}
	claimed, err := s.sources.Claim(ctx, id)
	if err != nil {
		return nil, internalError("claim source", err)
	}
	if !claimed {
		return nil, &models.ApiError{Code: http.StatusConflict, Error: errors.New("this source is already running")}
	}
	s.background(func(bg context.Context) { s.run(bg, src) })
	res := toSource(src)
	res.State = db.SourceRunning
	return &res, nil
}

func (s *collectService) RunDue(ctx context.Context) (*api.RunDueResponse, *models.ApiError) {
	due, err := s.sources.Due(ctx, s.now().UTC())
	if err != nil {
		return nil, internalError("due sources", err)
	}
	claimed := []*db.Source{}
	for _, src := range due {
		if src == nil {
			continue
		}
		ok, err := s.sources.Claim(ctx, src.ID)
		if err != nil {
			return nil, internalError("claim source", err)
		}
		if ok {
			claimed = append(claimed, src)
		}
	}
	if len(claimed) > 0 {
		// One source after another: the sites are read gently and ai-api is not flooded.
		s.background(func(bg context.Context) {
			for _, src := range claimed {
				s.run(bg, src)
			}
		})
	}
	return &api.RunDueResponse{Started: len(claimed)}, nil
}

// run collects one claimed source and records the result; it never returns an error to a caller.
func (s *collectService) run(ctx context.Context, src *db.Source) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	found, inserted, dups, err := s.collect(ctx, src)
	state, msg := db.SourceOK, ""
	if err != nil {
		state, msg = db.SourceError, runError(err)
		utils.Logger.Logger.Warnw("collect source failed", "source", src.ID, "error", err)
	}
	// The run's own context may be spent: record with a fresh one.
	rec, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	if err := s.sources.Finish(rec, src.ID, state, found, inserted, msg); err != nil {
		utils.Logger.Logger.Errorw("finish source run", "source", src.ID, "error", err)
	}
	if err := s.sources.Record(rec, db.Run{SourceID: &src.ID, Kind: "collect", Found: found, Inserted: inserted, Duplicates: dups, Error: msg}); err != nil {
		utils.Logger.Logger.Errorw("record source run", "source", src.ID, "error", err)
	}
}

// runError is the short message shown in « État » (no address, no stack).
func runError(err error) string {
	switch {
	case errors.Is(err, feeds.ErrBlocked):
		return "Lecture refusée par robots.txt"
	case errors.Is(err, context.DeadlineExceeded):
		return "Trop long : collecte arrêtée"
	}
	msg := err.Error()
	if strings.Contains(msg, "status 404") || strings.Contains(msg, "unexpected response") {
		return "Erreur : page changée"
	}
	return "Erreur : " + clip(msg, 120)
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// collect reads one source and stores its new internships for review. Offers already known are not read again.
func (s *collectService) collect(ctx context.Context, src *db.Source) (found, inserted, dups int, err error) {
	postings, err := s.reader.Read(ctx, src.Kind, src.Board, src.CareersURL, src.Places)
	if err != nil {
		return 0, 0, 0, err
	}
	found = len(postings)
	candidates := []feeds.Posting{}
	urls := []string{}
	for _, p := range postings {
		head := p.Title + "\n" + clip(p.Text, 2000)
		if p.URL == "" || !internshipRe.MatchString(head) {
			continue
		}
		candidates = append(candidates, p)
		urls = append(urls, p.URL)
	}
	known, err := s.jobs.KnownURLs(ctx, urls)
	if err != nil {
		return found, 0, 0, err
	}
	today := s.now().UTC().Format("2006-01-02")
	extracted := 0
	for _, p := range candidates {
		if known[p.URL] {
			dups++
			continue
		}
		if extracted >= maxExtract {
			break
		}
		extracted++
		company := firstOf(p.Company, src.Company)
		item := api.IngestJobItem{Title: p.Title, Company: src.Company, Location: p.Location, ContractType: "internship", SourceURL: p.URL,
			Description: p.Text}
		if p.PostedAt != nil {
			item.PostedAt = p.PostedAt.Format(time.RFC3339)
		}
		if p.Remote {
			item.WorkMode = "remote"
		}
		offer, aiErr := s.ai.ExtractOffer(ctx, ai.ExtractRequest{Text: p.Title + "\n\n" + p.Text, Title: p.Title, Company: company, Location: p.Location, Today: today})
		switch {
		case aiErr == nil && !offer.IsPFE:
			continue
		case aiErr == nil:
			applyOffer(&item, offer)
		case errors.Is(aiErr, ai.ErrUnavailable):
			// Stored as found; the admin completes it in the review queue.
		default:
			utils.Logger.Logger.Warnw("extract offer", "source", src.ID, "error", aiErr)
		}
		job, reason := buildJob(src.Company, item, s.now())
		if job == nil {
			utils.Logger.Logger.Infow("collected offer rejected", "source", src.ID, "reason", reason)
			continue
		}
		job.ReviewStatus, job.Origin, job.SourceID = db.ReviewPending, db.OriginSite, &src.ID
		ins, _, err := s.jobs.Upsert(ctx, job)
		if err != nil {
			return found, inserted, dups, err
		}
		if ins {
			inserted++
		} else {
			dups++
		}
	}
	return found, inserted, dups, nil
}

// applyOffer adds what ai-api read; the source's own title, company and URL stay.
func applyOffer(item *api.IngestJobItem, o *ai.Offer) {
	if o.Location != "" && item.Location == "" {
		item.Location = o.Location
	}
	item.StipendTND, item.DurationMonths = o.StipendTND, o.DurationMonths
	if o.WorkMode != "" {
		item.WorkMode = o.WorkMode
	}
	item.StartsOn, item.ClosesOn = o.StartsOn, o.ClosesOn
	item.Skills, item.PairOK, item.ApplyEmail = o.Skills, o.PairOK, o.ApplyEmail
	if slices.Contains(api.Topics, o.Topic) {
		item.Topic = o.Topic
	}
	if len(item.Skills) > maxSkills {
		item.Skills = item.Skills[:maxSkills]
	}
}

func firstOf(a, b string) string {
	if s := strings.TrimSpace(a); s != "" {
		return s
	}
	return b
}
