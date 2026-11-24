package services

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/repositories"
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
	now  func() time.Time
}

func NewPreferencesService(repo repositories.PreferencesRepository, jobs repositories.JobRepository) PreferencesService {
	return &preferencesService{repo: repo, jobs: jobs, now: time.Now}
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
	return p, nil
}

// unanswered counts the questions with no answer (screen 1.3: « 2 questions restantes »).
func unanswered(p api.Preferences) int {
	n := 0
	for _, empty := range []bool{len(p.Topics) == 0, len(p.Skills) == 0, len(p.Places) == 0, p.WorkMode == nil, p.StartMonth == nil,
		p.DurationMonths == nil, p.PaidOnly == nil, p.Team == nil} {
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
		Topics: p.Topics, Skills: p.Skills, Places: p.Places, WorkMode: p.WorkMode,
		DurationMonths: p.DurationMonths, PaidOnly: p.PaidOnly, Team: p.Team,
	}}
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
		empty := api.Preferences{Topics: []string{}, Skills: []string{}, Places: []string{}}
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
	saved, err := s.repo.Save(ctx, &db.Preferences{
		UserID: userID, Topics: p.Topics, Skills: p.Skills, Places: p.Places, WorkMode: p.WorkMode,
		StartMonth: start, DurationMonths: p.DurationMonths, PaidOnly: p.PaidOnly, Team: p.Team,
	})
	if err != nil {
		return nil, internalError("preferences save", err)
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
	if p.WorkMode != nil {
		f.WorkMode = *p.WorkMode
	}
	if p.DurationMonths != nil {
		f.Duration = *p.DurationMonths
	}
	if p.PaidOnly != nil && *p.PaidOnly {
		f.Paid = true
	}
	if p.Team != nil && *p.Team == "pair" {
		f.PairOK = true
	}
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
