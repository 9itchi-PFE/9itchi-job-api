package services

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/pkg/ai"
	"9itchi-job-api/repositories"
	"9itchi-job-api/services/mocks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const adminID = "99999999-8888-4777-8666-555555555555"

func newReview(jobs *mocks.JobRepository, x *fakeExtractor) *reviewService {
	return &reviewService{jobs: jobs, ai: x, now: func() time.Time { return fixedNow }}
}

func TestReviewList(t *testing.T) {
	closes := day.AddDate(0, 0, 10)
	jobs := &mocks.JobRepository{SearchFn: func(_ context.Context, f db.JobFilter) ([]*db.JobSummary, int, error) {
		switch {
		case f.ClosedBefore != nil:
			return nil, 1, nil
		case f.Review == db.ReviewHidden:
			return nil, 2, nil
		}
		return []*db.JobSummary{{ID: jobID, Title: "Portail développeur", Company: "Carthage Cloud", Origin: db.OriginLink, ReviewStatus: db.ReviewPending,
			ClosesOn: &closes}}, 3, nil
	}}
	res, apiErr := newReview(jobs, &fakeExtractor{}).List(context.Background(), api.ReviewQuery{})
	require.Nil(t, apiErr)
	assert.Equal(t, api.ReviewCounts{Pending: 3, Expired: 1, Hidden: 2}, res.Counts)
	require.Len(t, res.Items, 1)
	assert.Equal(t, "2026-06-11", *res.Items[0].ClosesOn)
	assert.Equal(t, db.ReviewPending, jobs.Filters[0].Review)
	assert.Equal(t, 30, jobs.Filters[0].Limit)
	assert.Equal(t, day, *jobs.Filters[1].ClosedBefore, "expired: closing date before today, in any state")
	assert.Equal(t, db.ReviewAny, jobs.Filters[1].Review)

	jobs.Filters = nil
	_, apiErr = newReview(jobs, &fakeExtractor{}).List(context.Background(), api.ReviewQuery{Tab: "expired"})
	require.Nil(t, apiErr)
	assert.NotNil(t, jobs.Filters[0].ClosedBefore)

	jobs.Filters = nil
	_, apiErr = newReview(jobs, &fakeExtractor{}).List(context.Background(), api.ReviewQuery{SourceID: strings.ToUpper(sourceID), Origin: db.OriginBoard})
	require.Nil(t, apiErr)
	require.Len(t, jobs.Filters, 3)
	for _, f := range jobs.Filters {
		assert.Equal(t, sourceID, f.SourceID, "the list and its badges keep one source")
		assert.Equal(t, db.OriginBoard, f.Origin)
	}

	jobs.Filters = nil
	_, apiErr = newReview(jobs, &fakeExtractor{}).List(context.Background(), api.ReviewQuery{Q: "  carthage   cloud "})
	require.Nil(t, apiErr)
	for _, f := range jobs.Filters {
		assert.Equal(t, "carthage cloud", f.Contains, "the list and its badges follow the search")
	}

	jobs.SearchFn = func(context.Context, db.JobFilter) ([]*db.JobSummary, int, error) { return nil, 0, errors.New("down") }
	_, apiErr = newReview(jobs, &fakeExtractor{}).List(context.Background(), api.ReviewQuery{})
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
}

func TestReviewChecksAndActions(t *testing.T) {
	past := day.AddDate(0, 0, -1)
	job := &db.Job{ID: jobID, Title: "Portail", Company: "Carthage Cloud", Description: strings.Repeat("a", 130), Skills: []string{"React"},
		ReviewStatus: db.ReviewPending, Origin: db.OriginLink}
	var set []string
	jobs := &mocks.JobRepository{
		GetByIDFn: func(context.Context, string) (*db.Job, error) { return job, nil },
		KnownCompaniesFn: func(_ context.Context, names []string) (map[string]bool, error) {
			assert.Equal(t, []string{"carthage cloud"}, names)
			return map[string]bool{"carthage cloud": true}, nil
		},
		SetReviewFn: func(_ context.Context, id, status, by string) (bool, error) {
			set = append(set, id, status, by)
			return id == jobID, nil
		},
	}
	svc := newReview(jobs, &fakeExtractor{})
	res, apiErr := svc.Get(context.Background(), jobID)
	require.Nil(t, apiErr)
	assert.Equal(t, []api.ReviewCheck{{Key: CheckCompany, OK: true}, {Key: CheckDeadline, OK: true}, {Key: CheckSubject, OK: true}, {Key: CheckStart, OK: false}},
		res.Checks)
	assert.Equal(t, db.OriginLink, res.Origin)

	job.ClosesOn, job.Description = &past, "court"
	res, _ = svc.Get(context.Background(), jobID)
	assert.False(t, res.Checks[1].OK, "deadline passed")
	assert.False(t, res.Checks[2].OK, "subject too short")

	_, apiErr = svc.Publish(context.Background(), adminID, strings.ToUpper(jobID))
	require.Nil(t, apiErr)
	assert.Equal(t, []string{jobID, db.ReviewPublished, adminID}, set)
	_, apiErr = svc.Hide(context.Background(), adminID, jobID)
	require.Nil(t, apiErr)
	assert.Equal(t, db.ReviewHidden, set[4])

	_, apiErr = svc.Publish(context.Background(), adminID, "00000000-0000-4000-8000-000000000000")
	assert.Equal(t, http.StatusNotFound, apiErr.Code)
	_, apiErr = svc.Publish(context.Background(), "admin", jobID)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)

	jobs.GetByIDFn = func(context.Context, string) (*db.Job, error) { return nil, repositories.ErrNotFound }
	_, apiErr = svc.Get(context.Background(), jobID)
	assert.Equal(t, http.StatusNotFound, apiErr.Code)
}

func TestReviewEdit(t *testing.T) {
	job := &db.Job{ID: jobID, Title: "Old", Company: "Carthage Cloud", SourceURL: "https://linkedin.com/posts/1", Source: "linkedin", ContractType: "internship"}
	jobs := &mocks.JobRepository{
		GetByIDFn: func(context.Context, string) (*db.Job, error) { return job, nil },
		EditFn:    func(context.Context, *db.Job) error { return nil },
	}
	months := 6
	res, apiErr := newReview(jobs, &fakeExtractor{}).Edit(context.Background(), jobID, api.EditJobRequest{
		Title: " Portail développeur ", Company: "Carthage Cloud", Location: "Tunis", Description: "Le sujet", DurationMonths: &months,
		WorkMode: "Hybride", StartsOn: "2027-02-10", Skills: []string{"React", "react"}, Topic: "cloud",
	})
	require.Nil(t, apiErr)
	require.NotNil(t, res)
	e := jobs.Edited
	assert.Equal(t, jobID, e.ID)
	assert.Equal(t, "Portail développeur", e.Title)
	assert.Equal(t, "hybrid", *e.WorkMode)
	assert.Equal(t, []string{"React"}, e.Skills)
	assert.Equal(t, "cloud", *e.Topic)

	_, apiErr = newReview(jobs, &fakeExtractor{}).Edit(context.Background(), jobID, api.EditJobRequest{Title: " ", Company: "C"})
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
}

func TestImportPost(t *testing.T) {
	stipend := 900
	x := &fakeExtractor{offers: map[string]*ai.Offer{"": {IsPFE: true, Title: "Portail développeur interne", Company: "Carthage Cloud",
		Description: "Construire le portail des développeurs.", StipendTND: &stipend, WorkMode: "remote", Skills: []string{"React", "Go"}, Topic: "cloud"}}}
	var stored *db.Job
	jobs := &mocks.JobRepository{
		UpsertFn: func(_ context.Context, j *db.Job) (bool, bool, error) { stored = j; return true, false, nil },
		GetByHashFn: func(_ context.Context, h string) (*db.Job, error) {
			s := *stored
			s.ID = jobID
			assert.Equal(t, stored.Hash, h)
			return &s, nil
		},
	}
	res, apiErr := newReview(jobs, x).ImportPost(context.Background(), api.ImportPostRequest{
		URL: "https://www.linkedin.com/posts/carthage-cloud_pfe-2027", Text: "  Nous recrutons un stagiaire PFE…  ",
	})
	require.Nil(t, apiErr)
	assert.Equal(t, jobID, res.ID)
	assert.Equal(t, db.OriginLink, res.Origin)
	assert.Equal(t, db.ReviewPending, res.ReviewStatus)
	assert.Equal(t, "linkedin", stored.Source)
	assert.Equal(t, "Carthage Cloud", stored.Company)
	assert.Equal(t, "Construire le portail des développeurs.", stored.Description)
	assert.Equal(t, 900, *stored.StipendTND)
	assert.Equal(t, "Nous recrutons un stagiaire PFE…", x.calls[0].Text)

	_, apiErr = newReview(jobs, &fakeExtractor{err: ai.ErrUnavailable}).ImportPost(context.Background(), api.ImportPostRequest{URL: "https://x.example/p", Text: "t"})
	assert.Equal(t, http.StatusServiceUnavailable, apiErr.Code)
	_, apiErr = newReview(jobs, &fakeExtractor{offers: map[string]*ai.Offer{"": {Title: "T"}}}).ImportPost(context.Background(), api.ImportPostRequest{URL: "https://x.example/p", Text: "t"})
	assert.Equal(t, http.StatusBadRequest, apiErr.Code, "no company found: the admin must give it")
	_, apiErr = newReview(jobs, x).ImportPost(context.Background(), api.ImportPostRequest{URL: "javascript:alert(1)", Text: "t"})
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	assert.Equal(t, "careers.acme.example", linkSource(mustURL(t, "https://careers.acme.example/x")))
	assert.Equal(t, "linkedin", linkSource(mustURL(t, "https://lnkd.in/abc")))
}

func mustURL(t *testing.T, raw string) *url.URL {
	u, err := url.Parse(raw)
	require.NoError(t, err)
	return u
}
