package services

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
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
	// runTimeout bounds reading one source, then storing its offers.
	runTimeout   = 15 * time.Minute
	defaultEvery = 24
	// parallelBoards bounds the boards read at the same time by RunDue.
	parallelBoards = 4
	// A source refusing its key is paused for maxPause; other failures pause it 2^fail_count hours, at most maxPause.
	maxPause = 24 * time.Hour
	// maxStudentTerms bounds the students' topics and skills added to the board queries (paid calls per term).
	maxStudentTerms = 10
	// parallelSites bounds the careers pages read at the same time (each is another company's host).
	parallelSites = 4
	// parallelExtract bounds the offers sent to ai-api at the same time.
	parallelExtract = 4
)

// internshipRe spots an internship in a title or the start of a text, before any AI call.
var internshipRe = regexp.MustCompile(`(?i)\b(pfe|stages?|stagiaires?|intern(s|ship|ships)?|fin d['’ ]?[ée]tudes?|end[- ]of[- ]stud(y|ies)|final[- ]year|graduation project|projet de fin)\b`)

// PostingReader reads a source's postings (core/feeds.Reader).
type PostingReader interface {
	Read(ctx context.Context, kind, board, careersURL string, places []string) ([]feeds.Posting, error)
}

// BoardReader reads one page of a job board from a cursor (core/feeds.BoardSet); Enabled is false for a board that
// cannot run (not built, or its key is missing).
type BoardReader interface {
	Fetch(ctx context.Context, kind string, cursor int, extra []string) (feeds.BoardResult, error)
	Enabled(kind string) bool
}

// TermSource gives the topics and skills most students chose (repositories.PreferencesRepository).
type TermSource interface {
	TopTerms(ctx context.Context, limit int) ([]string, error)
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
	// POST /admin/sources/run-all: start every enabled source now (not paused, not at its cap), in batch
	RunAll(ctx context.Context) (*api.RunDueResponse, *models.ApiError)
	// POST /internal/sources/run-due: start every source whose last run is older than its frequency
	RunDue(ctx context.Context) (*api.RunDueResponse, *models.ApiError)
}

type collectService struct {
	sources repositories.SourceRepository
	jobs    repositories.JobRepository
	reader  PostingReader
	boards  BoardReader
	terms   TermSource
	ai      OfferExtractor
	logos   LogoQueue
	// usage reports the paid calls of a keyed board to the admin credit tracker, with the key they went to (nil = off).
	usage func(provider string, amount int64, key string)
	now   func() time.Time
	// background runs work after the request returns (tests run it inline).
	background func(func(ctx context.Context))
	// aiSlots bounds the offers read by ai-api at the same time, across every source running here.
	aiSlots chan struct{}
}

func NewCollectService(sources repositories.SourceRepository, jobs repositories.JobRepository, reader PostingReader, boards BoardReader, terms TermSource,
	extractor OfferExtractor, logoQueue LogoQueue, usage func(provider string, amount int64, key string)) CollectService {
	return &collectService{sources: sources, jobs: jobs, reader: reader, boards: boards, terms: terms, ai: extractor, logos: logoQueue,
		usage: usage, now: time.Now, aiSlots: make(chan struct{}, parallelExtract),
		background: func(fn func(ctx context.Context)) {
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
		LastError: s.LastError, Note: s.Note, BlockedUntil: s.BlockedUntil, FailCount: s.FailCount, MonthlyCap: s.MonthlyCap,
		CallsUsed: s.CallsUsed}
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
	if kind != feeds.Page && !feeds.IsBoard(kind) && board == "" {
		return nil, badRequest("board is required for kind %s", kind)
	}
	every := req.EveryHours
	if every == 0 {
		every = defaultEvery
	}
	enabled := req.Enabled == nil || *req.Enabled
	return &db.Source{Company: company, CareersURL: raw, Kind: kind, Board: board, Places: clean(req.Places), EveryHours: every,
		Enabled: enabled, Note: strings.TrimSpace(req.Note), MonthlyCap: max(req.MonthlyCap, 0)}, nil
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
	return s.start(ctx, due)
}

// RunAll starts every enabled source now, due or not. A source that is paused, at its monthly cap, running, or a
// board without its key is skipped (it would only fail or spend); the count says how many.
func (s *collectService) RunAll(ctx context.Context) (*api.RunDueResponse, *models.ApiError) {
	all, err := s.sources.List(ctx)
	if err != nil {
		return nil, internalError("list sources", err)
	}
	now := s.now().UTC()
	month := now.Format("2006-01")
	runnable := make([]*db.Source, 0, len(all))
	for _, src := range all {
		capped := src != nil && src.MonthlyCap > 0 && src.CallsMonth != nil && src.CallsMonth.UTC().Format("2006-01") == month && src.CallsUsed >= src.MonthlyCap
		if src != nil && src.Enabled && !capped && (src.BlockedUntil == nil || !src.BlockedUntil.After(now)) {
			runnable = append(runnable, src)
		}
	}
	res, apiErr := s.start(ctx, runnable)
	if apiErr == nil {
		res.Skipped = len(all) - res.Started
	}
	return res, apiErr
}

// start claims the given sources and runs them in the background: boards (other hosts) and careers pages a few at a time.
func (s *collectService) start(ctx context.Context, list []*db.Source) (*api.RunDueResponse, *models.ApiError) {
	sites, boards := []*db.Source{}, []*db.Source{}
	for _, src := range list {
		if src == nil || (feeds.IsBoard(src.Kind) && !s.boards.Enabled(src.Kind)) {
			continue
		}
		ok, err := s.sources.Claim(ctx, src.ID)
		if err != nil {
			return nil, internalError("claim source", err)
		}
		switch {
		case !ok:
		case feeds.IsBoard(src.Kind):
			boards = append(boards, src)
		default:
			sites = append(sites, src)
		}
	}
	if len(sites)+len(boards) > 0 {
		s.background(func(bg context.Context) {
			var wg sync.WaitGroup
			for _, group := range []struct {
				list  []*db.Source
				width int
			}{{boards, parallelBoards}, {sites, parallelSites}} {
				slots := make(chan struct{}, group.width)
				for _, src := range group.list {
					wg.Add(1)
					go func() {
						defer wg.Done()
						slots <- struct{}{}
						defer func() { <-slots }()
						s.run(bg, src)
					}()
				}
			}
			wg.Wait()
		})
	}
	return &api.RunDueResponse{Started: len(sites) + len(boards)}, nil
}

// tally is what one run found, stored and spent, and where a board starts next time.
type tally struct {
	found, inserted, dups int
	cursor, calls         int
	key                   string
}

// run collects one claimed source and records the result; it never returns an error to a caller.
func (s *collectService) run(ctx context.Context, src *db.Source) {
	t, err := s.collect(ctx, src)
	res := db.RunResult{State: db.SourceOK, Found: t.found, Inserted: t.inserted, Cursor: t.cursor, Calls: t.calls}
	// Only keyed boards count calls (free boards report 0): the tracker lists them by kind.
	if t.calls > 0 && s.usage != nil {
		s.usage(src.Kind, int64(t.calls), t.key)
	}
	if err != nil {
		res.State, res.Error = db.SourceError, runError(err)
		res.FailCount, res.BlockedUntil = pause(err, src.FailCount, s.now().UTC())
		utils.Logger.Logger.Warnw("collect source failed", "source", src.ID, "error", err)
	}
	// The run's own context may be spent: record with a fresh one.
	rec, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	if err := s.sources.Finish(rec, src.ID, res); err != nil {
		utils.Logger.Logger.Errorw("finish source run", "source", src.ID, "error", err)
	}
	if err := s.sources.Record(rec, db.Run{SourceID: &src.ID, Kind: "collect", Found: t.found, Inserted: t.inserted, Duplicates: t.dups,
		Error: res.Error}); err != nil {
		utils.Logger.Logger.Errorw("record source run", "source", src.ID, "error", err)
	}
}

// pause is the circuit breaker after a failed run: a refused key pauses the source for a day; any other failure for
// 2^failures hours, at most a day. A successful run resets both (zero values).
func pause(err error, failCount int, now time.Time) (int, *time.Time) {
	fails := failCount + 1
	wait := maxPause
	if !errors.Is(err, feeds.ErrAuth) && fails < 5 {
		wait = min(time.Duration(1<<fails)*time.Hour, maxPause)
	}
	until := now.Add(wait)
	return fails, &until
}

// runError is the short message shown in « État » (no address, no stack).
func runError(err error) string {
	switch {
	case errors.Is(err, feeds.ErrBlocked):
		return "Lecture refusée par robots.txt"
	case errors.Is(err, context.DeadlineExceeded):
		return "Trop long : collecte arrêtée"
	case errors.Is(err, feeds.ErrAuth):
		return "Accès refusé : vérifier la clé ou les droits"
	case errors.Is(err, feeds.ErrRateLimited):
		return "Trop d'appels : reprise plus tard"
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
func (s *collectService) collect(ctx context.Context, src *db.Source) (tally, error) {
	t := tally{cursor: src.Cursor}
	readCtx, cancel := context.WithTimeout(ctx, runTimeout)
	candidates, err := s.read(readCtx, src, &t)
	cancel()
	if err != nil {
		return t, err
	}
	storeCtx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	return t, s.store(storeCtx, src, candidates, &t)
}

// read returns a source's postings that may be internships. A careers page is read whole; a board, one page from its
// cursor, then prefiltered.
func (s *collectService) read(ctx context.Context, src *db.Source, t *tally) ([]feeds.Posting, error) {
	candidates := []feeds.Posting{}
	if !feeds.IsBoard(src.Kind) {
		postings, err := s.reader.Read(ctx, src.Kind, src.Board, src.CareersURL, src.Places)
		if err != nil {
			return nil, err
		}
		t.found = len(postings)
		for _, p := range postings {
			if p.URL != "" && internshipRe.MatchString(p.Title+"\n"+clip(p.Text, 2000)) {
				candidates = append(candidates, p)
			}
		}
		return candidates, nil
	}
	res, err := s.boards.Fetch(ctx, src.Kind, src.Cursor, s.studentQueries(ctx))
	t.calls, t.key = res.Calls, res.Key
	if err != nil {
		return nil, err
	}
	t.found, t.cursor = len(res.Postings), max(res.Next, 0)
	now := s.now()
	for _, p := range res.Postings {
		if ok, _ := keep(p, src, now); ok {
			candidates = append(candidates, p)
		}
	}
	return candidates, nil
}

// pendingOffer is a candidate chosen for ai-api, with the fields the source decides.
type pendingOffer struct {
	p               feeds.Posting
	company, source string
	item            api.IngestJobItem
	offer           *ai.Offer
	aiErr           error
}

// internshipFirst moves the postings that name an internship ahead of the other engineering jobs (stable), so the
// cap on AI reads is spent on internships first.
func internshipFirst(c []feeds.Posting) {
	named := func(p feeds.Posting) bool {
		return boardInternRe.MatchString(p.Title+" "+p.Contract) || internshipRe.MatchString(p.Title)
	}
	sort.SliceStable(c, func(i, j int) bool { return named(c[i]) && !named(c[j]) })
}

// store sends the new candidates to ai-api and keeps the PFE offers for review. The offers are chosen one after the
// other (known or duplicate ones are dropped first), read by ai-api a few at a time, then stored in order.
func (s *collectService) store(ctx context.Context, src *db.Source, candidates []feeds.Posting, t *tally) error {
	board := feeds.IsBoard(src.Kind)
	internshipFirst(candidates)
	urls := make([]string, 0, len(candidates))
	for _, p := range candidates {
		urls = append(urls, p.URL)
	}
	known, err := s.jobs.KnownURLs(ctx, urls)
	if err != nil {
		return err
	}
	limit, origin := maxExtract, db.OriginSite
	if board {
		limit, origin = maxBoardExtract, db.OriginBoard
	}
	today := s.now().UTC().Format("2006-01-02")
	var chosen []*pendingOffer
	for _, p := range candidates {
		if known[p.URL] {
			t.dups++
			continue
		}
		// A careers page is one company's; a board names the company of each offer and, for an aggregator, where it found it.
		company, source := src.Company, src.Company
		if board {
			company, source = strings.TrimSpace(p.Company), firstOf(p.Source, src.Company)
			if company == "" {
				continue
			}
			same, err := s.jobs.GetByHash(ctx, JobHash(p.Title, company, p.Location))
			if err != nil && !errors.Is(err, repositories.ErrNotFound) {
				return err
			}
			if same != nil {
				t.dups++
				continue
			}
		}
		if len(chosen) >= limit {
			break
		}
		item := api.IngestJobItem{Title: p.Title, Company: company, Location: p.Location, ContractType: contractOf(p.Title + " " + p.Contract), SourceURL: p.URL,
			Description: p.Text}
		if p.PostedAt != nil {
			item.PostedAt = p.PostedAt.Format(time.RFC3339)
		}
		if p.Remote {
			item.WorkMode = "remote"
		}
		chosen = append(chosen, &pendingOffer{p: p, company: company, source: source, item: item})
	}
	var wg sync.WaitGroup
	for _, c := range chosen {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case s.aiSlots <- struct{}{}:
				defer func() { <-s.aiSlots }()
			case <-ctx.Done():
				c.aiErr = ctx.Err()
				return
			}
			c.offer, c.aiErr = s.ai.ExtractOffer(ctx, ai.ExtractRequest{Text: c.p.Title + "\n\n" + c.p.Text, Title: c.p.Title, Company: firstOf(c.p.Company, c.company),
				Location: c.p.Location, Today: today})
		}()
	}
	wg.Wait()
	for _, c := range chosen {
		p, item, offer, aiErr := c.p, c.item, c.offer, c.aiErr
		switch {
		case aiErr == nil && !offer.IsPFE && !wanted(p.Title+" "+p.Contract):
			continue
		case aiErr == nil:
			applyOffer(&item, offer)
		case errors.Is(aiErr, ai.ErrUnavailable):
			// Stored as found; the admin completes it in the review queue.
		default:
			utils.Logger.Logger.Warnw("extract offer", "source", src.ID, "error", aiErr)
		}
		job, reason := buildJob(c.source, item, s.now())
		if job == nil {
			utils.Logger.Logger.Infow("collected offer rejected", "source", src.ID, "reason", reason)
			continue
		}
		job.ReviewStatus, job.Origin, job.SourceID = db.ReviewPending, origin, &src.ID
		if aiErr == nil && publishable(job) == "" {
			// Read whole by the AI: every student sees it now. The rest waits for an admin.
			job.ReviewStatus = db.ReviewPublished
		}
		ins, _, err := s.jobs.Upsert(ctx, job)
		if err != nil {
			return err
		}
		if ins {
			queueLogos(ctx, s.logos, job.Company)
			t.inserted++
		} else {
			t.dups++
		}
	}
	return nil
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

// studentQueries gives the students' most chosen topics and skills as extra board queries (« react », « data »), so an offer
// found for one student's profile is collected once and shown to every student. An error only drops them.
func (s *collectService) studentQueries(ctx context.Context) []string {
	if s.terms == nil {
		return nil
	}
	terms, err := s.terms.TopTerms(ctx, maxStudentTerms)
	if err != nil {
		utils.Logger.Logger.Warnw("student terms", "error", err)
		return nil
	}
	return terms
}
