package services

import (
	"context"
	"time"

	"9itchi-job-api/core"
	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/repositories"
	"9itchi-job-api/utils"
)

const (
	// closingWithinDays is how long before its closing date a saved offer is reminded.
	closingWithinDays = 3
	// digestEvery is the shortest time between two digests of new offers for one student: at most one a day, with
	// room for a scheduler that does not tick at the same minute every day.
	digestEvery = 20 * time.Hour
	// alertBatch bounds one call; the rest is taken at the next one.
	alertBatch = 200
)

// AlertService raises the alerts a student can switch on in « Paramètres → Alertes »: a saved offer that closes
// soon, and new offers for them. It only raises events: notification-api decides, from the student's settings,
// whether each becomes a notification, an email, both or nothing.
type AlertService interface {
	// POST /internal/alerts/closing: remind the saved offers that close within 3 days, once each
	SendClosing(ctx context.Context) (*api.AlertsResponse, *models.ApiError)
	// POST /internal/alerts/matches: tell the students who have new offers since their last digest, once a day at most
	SendMatches(ctx context.Context) (*api.AlertsResponse, *models.ApiError)
}

type alertService struct {
	repo   repositories.AlertRepository
	jobs   repositories.JobRepository
	events core.Publisher
	now    func() time.Time
}

func NewAlertService(repo repositories.AlertRepository, jobs repositories.JobRepository, events core.Publisher) AlertService {
	return &alertService{repo: repo, jobs: jobs, events: events, now: time.Now}
}

// today is the current day in Tunis, as the date the closing dates are compared with.
func (s *alertService) today() time.Time {
	y, m, d := s.now().In(tunis).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (s *alertService) SendClosing(ctx context.Context) (*api.AlertsResponse, *models.ApiError) {
	today := s.today()
	claimed, err := s.repo.ClaimClosing(ctx, today, today.AddDate(0, 0, closingWithinDays), alertBatch)
	if err != nil {
		return nil, internalError("claim closing alerts", err)
	}
	res := &api.AlertsResponse{}
	for _, a := range claimed {
		payload := map[string]any{
			"user_id": a.UserID, "job_id": a.JobID, "job_title": a.Title, "company": a.Company,
			"closes_on": a.ClosesOn.Format(time.DateOnly), "days_left": int(a.ClosesOn.Sub(today).Hours() / 24),
		}
		if err := s.events.Publish(ctx, core.EventJobClosingSoon, payload); err != nil {
			// Not raised: the claim is given back so that the next call tries again.
			utils.Logger.Logger.Warnw("publish event", "event", core.EventJobClosingSoon, "job_id", a.JobID, "error", err)
			if rerr := s.repo.ReleaseClosing(ctx, a.UserID, a.JobID); rerr != nil {
				utils.Logger.Logger.Errorw("release closing alert", "job_id", a.JobID, "error", rerr)
			}
			res.Failed++
			continue
		}
		res.Sent++
	}
	return res, nil
}

func (s *alertService) SendMatches(ctx context.Context) (*api.AlertsResponse, *models.ApiError) {
	claimed, err := s.repo.ClaimDigests(ctx, s.now().Add(-digestEvery), alertBatch)
	if err != nil {
		return nil, internalError("claim match digests", err)
	}
	today := s.today()
	res := &api.AlertsResponse{}
	for _, c := range claimed {
		count, err := s.newOffers(ctx, c, today)
		if err == nil && count == 0 {
			// Nothing new: the student is asked about again in a day.
			continue
		}
		if err == nil {
			err = s.events.Publish(ctx, core.EventJobsMatched, map[string]any{"user_id": c.UserID, "count": count})
		}
		if err != nil {
			// Not counted or not raised: the claim is given back so that the next call tries again.
			utils.Logger.Logger.Warnw("match digest", "event", core.EventJobsMatched, "error", err)
			if rerr := s.repo.ReleaseDigest(ctx, c.UserID, c.Previous); rerr != nil {
				utils.Logger.Logger.Errorw("release match digest", "error", rerr)
			}
			res.Failed++
			continue
		}
		res.Sent++
	}
	return res, nil
}

// newOffers counts the open offers that fit a student's preferences and became visible since they were last told
// (since they answered, the first time).
func (s *alertService) newOffers(ctx context.Context, c db.DigestClaim, today time.Time) (int, error) {
	since := c.UpdatedAt
	if c.Previous != nil {
		since = *c.Previous
	}
	f := Filter(toAPI(&c.Preferences).Preferences, c.StartMonth, today)
	f.Limit, f.VisibleSince = 0, &since
	_, count, err := s.jobs.Search(ctx, f)
	return count, err
}
