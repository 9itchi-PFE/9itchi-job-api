package services

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"9itchi-job-api/core"
	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/repositories"
	"9itchi-job-api/utils"
)

// PreferencesService keeps what each student wants and counts the offers that fit it (screen 1.3).
type PreferencesService interface {
	// GET /preferences: saved choices, or every question unanswered
	Get(ctx context.Context, userID string) (*api.PreferencesResponse, *models.ApiError)
	// PUT /preferences: save the choices
	Save(ctx context.Context, userID string, p api.Preferences) (*api.PreferencesResponse, *models.ApiError)
	// POST /preferences/preview: count the open offers for choices not saved yet
	Preview(ctx context.Context, p api.Preferences) (*api.PreferencesPreview, *models.ApiError)
}

type preferencesService struct {
	repo repositories.PreferencesRepository
	jobs repositories.JobRepository
	// events announces the first time a student says what they look for; nil announces nothing.
	events core.Publisher
	now    func() time.Time
}

// NewPreferencesService builds the service. events is optional (at most one): without it nothing is announced.
func NewPreferencesService(repo repositories.PreferencesRepository, jobs repositories.JobRepository, events ...core.Publisher) PreferencesService {
	s := &preferencesService{repo: repo, jobs: jobs, now: time.Now}
	if len(events) > 0 {
		s.events = events[0]
	}
	return s
}

// clean trims, drops blanks and duplicates (case-insensitive), keeping the first spelling.
func clean(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		k := strings.ToLower(s)
		if s == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, s)
	}
	return out
}

func normalize(p api.Preferences) (api.Preferences, *models.ApiError) {
	p.Topics, p.Skills, p.Places = clean(p.Topics), clean(p.Skills), clean(p.Places)
	for _, t := range p.Topics {
		if !slices.Contains(api.Topics, t) {
			return p, badRequest("unknown topic %q", t)
		}
	}
	if slices.Contains(p.Places, api.PlaceAnywhere) {
		p.Places = []string{api.PlaceAnywhere}
	}
	p.WorkModes = uniqueSorted(p.WorkModes)
	p.Durations = uniqueSorted(p.Durations)
	return p, nil
}

// uniqueSorted drops duplicates so the same choice is never stored twice.
func uniqueSorted[T cmp.Ordered](in []T) []T {
	out := slices.Clone(in)
	slices.Sort(out)
	return slices.Compact(out)
}

// unanswered counts the questions with no answer (screen 1.3: « 2 questions restantes »).
func unanswered(p api.Preferences) int {
	n := 0
	for _, empty := range []bool{len(p.Topics) == 0, len(p.Skills) == 0, len(p.Places) == 0, len(p.WorkModes) == 0, p.StartMonth == nil,
		len(p.Durations) == 0} {
		if empty {
			n++
		}
	}
	return n
}

func startMonth(s *string) (*time.Time, *models.ApiError) {
	if s == nil {
		return nil, nil
	}
	t, err := time.Parse("2006-01", *s)
	if err != nil {
		return nil, badRequest("start_month must be YYYY-MM")
	}
	return &t, nil
}

func toAPI(p *db.Preferences) api.PreferencesResponse {
	out := api.PreferencesResponse{Preferences: api.Preferences{
		Topics: p.Topics, Skills: p.Skills, Places: p.Places, WorkModes: p.WorkModes,
	}}
	for _, d := range p.Durations {
		out.Durations = append(out.Durations, int(d))
	}
	if out.WorkModes == nil {
		out.WorkModes = []string{}
	}
	if out.Durations == nil {
		out.Durations = []int{}
	}
	if p.StartMonth != nil {
		m := p.StartMonth.Format("2006-01")
		out.StartMonth = &m
	}
	if out.Topics == nil {
		out.Topics = []string{}
	}
	if out.Skills == nil {
		out.Skills = []string{}
	}
	if out.Places == nil {
		out.Places = []string{}
	}
	at := p.UpdatedAt
	out.UpdatedAt = &at
	out.Unanswered = unanswered(out.Preferences)
	return out
}

func (s *preferencesService) Get(ctx context.Context, userID string) (*api.PreferencesResponse, *models.ApiError) {
	if !uuidRe.MatchString(userID) {
		return nil, badRequest("invalid user id")
	}
	p, err := s.repo.Get(ctx, userID)
	if errors.Is(err, repositories.ErrNotFound) {
		empty := api.Preferences{Topics: []string{}, Skills: []string{}, Places: []string{}, WorkModes: []string{}, Durations: []int{}}
		return &api.PreferencesResponse{Preferences: empty, Unanswered: unanswered(empty)}, nil
	}
	if err != nil {
		return nil, internalError("preferences get", err)
	}
	res := toAPI(p)
	return &res, nil
}

func (s *preferencesService) Save(ctx context.Context, userID string, in api.Preferences) (*api.PreferencesResponse, *models.ApiError) {
	if !uuidRe.MatchString(userID) {
		return nil, badRequest("invalid user id")
	}
	p, apiErr := normalize(in)
	if apiErr != nil {
		return nil, apiErr
	}
	start, apiErr := startMonth(p.StartMonth)
	if apiErr != nil {
		return nil, apiErr
	}
	durations := make([]int16, len(p.Durations))
	for i, d := range p.Durations {
		durations[i] = int16(d)
	}
	// Known before the save: whether these are the student's first answers (the step « said what they look for »
	// of the statistics). A lookup that fails counts as not first: the figure is lost, the save goes on.
	_, getErr := s.repo.Get(ctx, userID)
	first := errors.Is(getErr, repositories.ErrNotFound)
	saved, err := s.repo.Save(ctx, &db.Preferences{
		UserID: userID, Topics: p.Topics, Skills: p.Skills, Places: p.Places, WorkModes: p.WorkModes,
		StartMonth: start, Durations: durations,
	})
	if err != nil {
		return nil, internalError("preferences save", err)
	}
	if first && s.events != nil {
		if err := s.events.Publish(ctx, core.EventPreferencesFirstSaved, map[string]any{"user_id": userID}); err != nil {
			utils.Logger.Logger.Warnw("publish event", "event", core.EventPreferencesFirstSaved, "error", err)
		}
	}
	res := toAPI(saved)
	return &res, nil
}

// Filter turns preferences into the offer filter (also used later for recommendations).
func Filter(p api.Preferences, start *time.Time, today time.Time) db.JobFilter {
	f := db.JobFilter{Topics: p.Topics, Skills: p.Skills, StartMonth: start, OpenOn: &today, Limit: 1}
	for _, place := range p.Places {
		switch place {
		case api.PlaceAnywhere:
		case api.PlaceRemote:
			f.AnyRemote = true
		default:
			f.Places = append(f.Places, place)
		}
	}
	if slices.Contains(p.Places, api.PlaceAnywhere) {
		f.Places, f.AnyRemote = nil, false
	}
	f.WorkModes = p.WorkModes
	f.Durations = p.Durations
	return f
}

func (s *preferencesService) Preview(ctx context.Context, in api.Preferences) (*api.PreferencesPreview, *models.ApiError) {
	p, apiErr := normalize(in)
	if apiErr != nil {
		return nil, apiErr
	}
	start, apiErr := startMonth(p.StartMonth)
	if apiErr != nil {
		return nil, apiErr
	}
	today := s.now().UTC().Truncate(24 * time.Hour)
	_, total, err := s.jobs.Search(ctx, Filter(p, start, today))
	if err != nil {
		return nil, internalError("preferences preview", err)
	}
	return &api.PreferencesPreview{Count: total, Unanswered: unanswered(p)}, nil
}
