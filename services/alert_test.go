package services

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"9itchi-job-api/core"
	"9itchi-job-api/models/db"
	"9itchi-job-api/services/mocks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recorder is a core.Publisher that keeps what it was given and fails for the users in failFor.
type recorder struct {
	events  []string
	sent    []map[string]any
	failFor map[string]bool
}

func (r *recorder) Publish(_ context.Context, event string, payload any) error {
	p, _ := payload.(map[string]any)
	if user, _ := p["user_id"].(string); r.failFor[user] {
		return errors.New("broker down")
	}
	r.events = append(r.events, event)
	r.sent = append(r.sent, p)
	return nil
}

const uid2 = "22222222-2222-4222-8222-222222222222"

func newAlerts(now time.Time) (*alertService, *mocks.AlertRepository, *mocks.JobRepository, *recorder) {
	repo, jobs, events := &mocks.AlertRepository{}, &mocks.JobRepository{}, &recorder{failFor: map[string]bool{}}
	return &alertService{repo: repo, jobs: jobs, events: events, now: func() time.Time { return now }}, repo, jobs, events
}

func TestSendClosingRaisesOneEventPerSavedOffer(t *testing.T) {
	// 23:30 UTC is already the next day in Tunis: the window starts on the 2nd.
	svc, repo, _, events := newAlerts(time.Date(2026, 6, 1, 23, 30, 0, 0, time.UTC))
	var from, until time.Time
	var limit int
	repo.ClaimClosingFn = func(_ context.Context, f, u time.Time, l int) ([]db.ClosingAlert, error) {
		from, until, limit = f, u, l
		return []db.ClosingAlert{
			{UserID: uid, JobID: "j1", Title: "Stage PFE Go", Company: "Acme", ClosesOn: time.Date(2026, 6, 4, 0, 0, 0, 0, time.UTC)},
			{UserID: uid2, JobID: "j2", Title: "Stage data", Company: "Beta", ClosesOn: time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC)},
		}, nil
	}
	res, apiErr := svc.SendClosing(context.Background())
	require.Nil(t, apiErr)
	assert.Equal(t, 2, res.Sent)
	assert.Zero(t, res.Failed)
	assert.Equal(t, time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC), from, "today in Tunis")
	assert.Equal(t, time.Date(2026, 6, 5, 0, 0, 0, 0, time.UTC), until, "three days ahead")
	assert.Equal(t, alertBatch, limit)
	assert.Equal(t, []string{core.EventJobClosingSoon, core.EventJobClosingSoon}, events.events)
	assert.Equal(t, map[string]any{"user_id": uid, "job_id": "j1", "job_title": "Stage PFE Go", "company": "Acme", "closes_on": "2026-06-04", "days_left": 2}, events.sent[0])
	assert.Equal(t, 0, events.sent[1]["days_left"], "closes today")
	assert.Empty(t, repo.ReleasedClosing)
}

func TestSendClosingGivesBackWhatCouldNotBeRaised(t *testing.T) {
	svc, repo, _, events := newAlerts(fixedNow)
	events.failFor[uid] = true
	repo.ReleaseErr = errors.New("db down") // logged, the run goes on
	repo.ClaimClosingFn = func(context.Context, time.Time, time.Time, int) ([]db.ClosingAlert, error) {
		return []db.ClosingAlert{{UserID: uid, JobID: "j1", ClosesOn: fixedNow}, {UserID: uid2, JobID: "j2", ClosesOn: fixedNow}}, nil
	}
	res, apiErr := svc.SendClosing(context.Background())
	require.Nil(t, apiErr)
	assert.Equal(t, 1, res.Sent)
	assert.Equal(t, 1, res.Failed)
	assert.Equal(t, []string{uid + "/j1"}, repo.ReleasedClosing)

	repo.ClaimClosingFn = func(context.Context, time.Time, time.Time, int) ([]db.ClosingAlert, error) {
		return nil, errors.New("db down")
	}
	_, apiErr = svc.SendClosing(context.Background())
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}

func TestSendMatchesCountsWhatIsNewSinceTheLastDigest(t *testing.T) {
	svc, repo, jobs, events := newAlerts(fixedNow)
	answered := fixedNow.Add(-48 * time.Hour)
	told := fixedNow.Add(-26 * time.Hour)
	start := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	var before time.Time
	repo.ClaimDigestsFn = func(_ context.Context, b time.Time, _ int) ([]db.DigestClaim, error) {
		before = b
		return []db.DigestClaim{
			{Preferences: db.Preferences{UserID: uid, Skills: []string{"Go"}, Places: []string{"Sfax", "remote"}, StartMonth: &start, Durations: []int16{6}, UpdatedAt: answered}, Previous: &told},
			{Preferences: db.Preferences{UserID: uid2, Topics: []string{"web"}, UpdatedAt: answered}},
			{Preferences: db.Preferences{UserID: "33333333-3333-4333-8333-333333333333", UpdatedAt: answered}, Previous: &told},
		}, nil
	}
	filters := map[string]db.JobFilter{}
	counts := map[string]int{"Go": 4, "web": 1}
	jobs.SearchFn = func(_ context.Context, f db.JobFilter) ([]*db.JobSummary, int, error) {
		key := ""
		switch {
		case len(f.Skills) > 0:
			key = f.Skills[0]
		case len(f.Topics) > 0:
			key = f.Topics[0]
		}
		filters[key] = f
		return nil, counts[key], nil
	}
	res, apiErr := svc.SendMatches(context.Background())
	require.Nil(t, apiErr)
	assert.Equal(t, 2, res.Sent, "the student with nothing new is not told")
	assert.Zero(t, res.Failed)
	assert.Equal(t, fixedNow.Add(-digestEvery), before)
	assert.Equal(t, []map[string]any{{"user_id": uid, "count": 4}, {"user_id": uid2, "count": 1}}, events.sent)
	assert.Equal(t, []string{core.EventJobsMatched, core.EventJobsMatched}, events.events)
	assert.Empty(t, repo.ReleasedDigests)

	f := filters["Go"]
	assert.Equal(t, told, *f.VisibleSince, "since the last digest")
	assert.Zero(t, f.Limit, "the count only")
	assert.Equal(t, []string{"Sfax"}, f.Places)
	assert.True(t, f.AnyRemote)
	assert.Equal(t, []int{6}, f.Durations)
	assert.Equal(t, start, *f.StartMonth)
	assert.Equal(t, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), *f.OpenOn, "open offers only")
	assert.Equal(t, "", f.Review, "published offers only")
	assert.Equal(t, answered, *filters["web"].VisibleSince, "never told: since the answers")
}

func TestSendMatchesGivesBackWhatCouldNotBeRaised(t *testing.T) {
	svc, repo, jobs, events := newAlerts(fixedNow)
	told := fixedNow.Add(-30 * time.Hour)
	events.failFor[uid] = true
	repo.ClaimDigestsFn = func(context.Context, time.Time, int) ([]db.DigestClaim, error) {
		return []db.DigestClaim{
			{Preferences: db.Preferences{UserID: uid, Topics: []string{"web"}}, Previous: &told},
			{Preferences: db.Preferences{UserID: uid2, Topics: []string{"data"}}},
		}, nil
	}
	jobs.SearchFn = func(_ context.Context, f db.JobFilter) ([]*db.JobSummary, int, error) {
		if f.Topics[0] == "data" {
			return nil, 0, errors.New("db down")
		}
		return nil, 3, nil
	}
	res, apiErr := svc.SendMatches(context.Background())
	require.Nil(t, apiErr)
	assert.Zero(t, res.Sent)
	assert.Equal(t, 2, res.Failed)
	assert.Equal(t, map[string]*time.Time{uid: &told, uid2: nil}, repo.ReleasedDigests, "each goes back to when it was last told")

	repo.ClaimDigestsFn = func(context.Context, time.Time, int) ([]db.DigestClaim, error) { return nil, errors.New("db down") }
	_, apiErr = svc.SendMatches(context.Background())
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}
