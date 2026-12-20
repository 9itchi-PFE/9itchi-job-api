package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"testing"
	"time"

	"9itchi-job-api/core/logos"
	"9itchi-job-api/internal/testpdf"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/pkg/ai"
	"9itchi-job-api/repositories"
	"9itchi-job-api/services/mocks"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var logoNow = time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)

// fakeLogoAuto keeps logos and the queue in memory, as the tables would.
type fakeLogoAuto struct {
	sources  map[string]string // company key -> source of its logo
	tries    map[string]int
	last     map[string]string
	queued   map[string]string
	saved    []string // sources saved, in order
	done     []string
	hints    db.LogoHints
	hintsErr error
	due      []db.LogoAttempt
	dueLimit int
	hold     time.Duration
}

func newFakeLogoAuto() *fakeLogoAuto {
	return &fakeLogoAuto{sources: map[string]string{}, tries: map[string]int{}, last: map[string]string{},
		queued: map[string]string{}}
}

func (f *fakeLogoAuto) Enqueue(_ context.Context, companies map[string]string) error {
	for k, c := range companies {
		if _, ok := f.sources[k]; !ok {
			f.queued[k] = c
		}
	}
	return nil
}
func (f *fakeLogoAuto) Claim(_ context.Context, limit int, hold time.Duration) ([]db.LogoAttempt, error) {
	f.dueLimit, f.hold = limit, hold
	return f.due, nil
}
func (f *fakeLogoAuto) Missed(_ context.Context, key, _ string, last string) error {
	f.tries[key]++
	f.last[key] = last
	return nil
}
func (f *fakeLogoAuto) Done(_ context.Context, key string) error {
	f.done = append(f.done, key)
	delete(f.queued, key)
	delete(f.tries, key)
	return nil
}
func (f *fakeLogoAuto) Source(_ context.Context, key string) (string, error) {
	if s, ok := f.sources[key]; ok {
		return s, nil
	}
	return "", repositories.ErrNotFound
}
func (f *fakeLogoAuto) SetAuto(_ context.Context, key, company string, data []byte, source string) (*db.CompanyLogo, error) {
	if f.sources[key] == logoSourceAdmin {
		return nil, repositories.ErrConflict
	}
	if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
		return nil, err
	}
	f.sources[key] = source
	f.saved = append(f.saved, source)
	return &db.CompanyLogo{CompanyKey: key, Company: company, UpdatedAt: logoNow}, nil
}
func (f *fakeLogoAuto) Hints(context.Context, string) (*db.LogoHints, error) {
	if f.hintsErr != nil {
		return nil, f.hintsErr
	}
	h := f.hints
	return &h, nil
}

type fakeLogoSearch struct {
	images  map[string][]logos.Candidate // domain -> what its site and the icon services give
	guess   string
	domains []string
	onFind  func()
}

func (f *fakeLogoSearch) Find(_ context.Context, domain string, accept func(logos.Candidate) bool) (logos.Candidate, bool) {
	f.domains = append(f.domains, domain)
	if f.onFind != nil {
		f.onFind()
	}
	for _, c := range f.images[domain] {
		if accept(c) {
			return c, true
		}
	}
	return logos.Candidate{}, false
}
func (f *fakeLogoSearch) GuessDomain(context.Context, string) string { return f.guess }

type fakeCover struct {
	page []byte
	err  error
}

func (f *fakeCover) FirstPage(context.Context, []byte) ([]byte, error) { return f.page, f.err }

type fakeLogoAI struct {
	locate func(ai.LogoLocateRequest) (*ai.LogoBox, error)
	check  func(ai.LogoCheckRequest) (bool, error)
	checks []string
}

func (f *fakeLogoAI) LocateLogo(_ context.Context, r ai.LogoLocateRequest) (*ai.LogoBox, error) {
	if f.locate == nil {
		return nil, ai.ErrUnavailable
	}
	return f.locate(r)
}
func (f *fakeLogoAI) CheckLogo(_ context.Context, r ai.LogoCheckRequest) (bool, error) {
	f.checks = append(f.checks, r.Domain)
	if f.check == nil {
		return true, nil
	}
	return f.check(r)
}

type fakeLogoBooks struct {
	book *db.Book
	pdf  []byte
}

func (f *fakeLogoBooks) GetByID(context.Context, string) (*db.Book, error) {
	if f.book == nil {
		return nil, repositories.ErrNotFound
	}
	return f.book, nil
}
func (f *fakeLogoBooks) GetFile(context.Context, string) (*db.BookFile, error) {
	if f.pdf == nil {
		return nil, repositories.ErrNotFound
	}
	return &db.BookFile{Data: f.pdf}, nil
}

func newTestLogoFinder(repo *fakeLogoAuto, books *fakeLogoBooks, search *fakeLogoSearch, cover CoverRenderer, a *fakeLogoAI) *logoFinderService {
	return &logoFinderService{repo: repo, books: books, search: search, cover: cover, ai: a, now: func() time.Time { return logoNow },
		background: func(fn func(ctx context.Context)) { fn(context.Background()) }}
}

func site(t *testing.T, side int) logos.Candidate {
	return logos.Candidate{PNG: pngOf(t, side, side), Source: logos.SourceSite, Strategy: "icons"}
}

func TestBookCoverComesFirstAndIsCropped(t *testing.T) {
	repo := newFakeLogoAuto()
	repo.hints.BookID = "b1"
	search := &fakeLogoSearch{images: map[string][]logos.Candidate{"acme.tn": {site(t, 180)}}}
	a := &fakeLogoAI{locate: func(r ai.LogoLocateRequest) (*ai.LogoBox, error) {
		assert.Equal(t, "Acme", r.Company)
		return &ai.LogoBox{Found: true, Box: [4]int{100, 100, 300, 200}}, nil
	}}
	svc := newTestLogoFinder(repo, &fakeLogoBooks{pdf: testpdf.Build("Contact : rh@acme.tn")}, search, &fakeCover{page: pngOf(t, 1000, 1400)}, a)

	item, apiErr := svc.Find(context.Background(), " Acme ")
	require.Nil(t, apiErr)
	assert.Equal(t, "acme", item.Key)
	assert.Equal(t, []string{logos.SourceBookCover}, repo.saved)
	assert.Empty(t, search.domains, "the website is not read when the cover has the logo")
	assert.Empty(t, a.checks, "a logo found on the company's own book is not checked")
}

func TestSmallCoverLogoFallsBackToTheSite(t *testing.T) {
	repo := newFakeLogoAuto()
	repo.hints.BookID = "b1"
	search := &fakeLogoSearch{images: map[string][]logos.Candidate{"acme.tn": {site(t, 180)}}}
	a := &fakeLogoAI{locate: func(ai.LogoLocateRequest) (*ai.LogoBox, error) {
		// 40 thousandths of 1000 px + 2 x 4% padding: 120 px wide, but 10 + 80 thousandths of 500 px = 45 px high.
		return &ai.LogoBox{Found: true, Box: [4]int{100, 100, 140, 110}}, nil
	}}
	svc := newTestLogoFinder(repo, &fakeLogoBooks{pdf: testpdf.Build("Site : www.acme.tn")}, search, &fakeCover{page: pngOf(t, 1000, 500)}, a)

	_, apiErr := svc.Find(context.Background(), "Acme")
	require.Nil(t, apiErr)
	assert.Equal(t, []string{logos.SourceSite}, repo.saved)
	assert.Equal(t, []string{"acme.tn"}, search.domains, "the domain the PDF names")
	assert.Equal(t, []string{"acme.tn"}, a.checks)
}

func TestNoCoverWithoutMutool(t *testing.T) {
	repo := newFakeLogoAuto()
	repo.hints.BookID = "b1"
	search := &fakeLogoSearch{images: map[string][]logos.Candidate{"acme.tn": {site(t, 180)}}}
	a := &fakeLogoAI{locate: func(ai.LogoLocateRequest) (*ai.LogoBox, error) {
		t.Error("no cover to read")
		return nil, nil
	}}
	svc := newTestLogoFinder(repo, &fakeLogoBooks{pdf: testpdf.Build("www.acme.tn")}, search, nil, a)
	_, apiErr := svc.Find(context.Background(), "Acme")
	require.Nil(t, apiErr)
	assert.Equal(t, []string{logos.SourceSite}, repo.saved)
}

func TestDomainHintsOrder(t *testing.T) {
	repo := newFakeLogoAuto()
	repo.hints = db.LogoHints{BookID: "b1",
		Links:  []string{"https://www.linkedin.com/jobs/1", "https://careers.acme-group.com/offre/2"},
		Emails: []string{"jane@gmail.com", "rh@mail.acme.fr"}}
	search := &fakeLogoSearch{guess: "acme.com"}
	svc := newTestLogoFinder(repo, &fakeLogoBooks{pdf: testpdf.Build("Postulez sur www.acme.com.tn")}, search, nil, &fakeLogoAI{})

	_, apiErr := svc.Find(context.Background(), "Acme")
	assert.Equal(t, http.StatusNotFound, apiErr.Code)
	assert.Equal(t, []string{"acme.com.tn", "acme-group.com", "acme.fr", "acme.com"}, search.domains,
		"the PDF, the offer link (not a job board), the recruiter address (not a webmail), then the guess")
}

func TestCheckGate(t *testing.T) {
	down := func(ai.LogoCheckRequest) (bool, error) { return false, fmt.Errorf("%w: status 503", ai.ErrUnavailable) }
	for _, tc := range []struct {
		name  string
		hints db.LogoHints
		guess string
		check func(ai.LogoCheckRequest) (bool, error)
		saved bool
	}{
		{"not the company's logo", db.LogoHints{Links: []string{"https://acme.tn/jobs"}}, "", func(ai.LogoCheckRequest) (bool, error) { return false, nil }, false},
		{"the company's logo", db.LogoHints{Links: []string{"https://acme.tn/jobs"}}, "", nil, true},
		{"AI down, domain from an offer", db.LogoHints{Links: []string{"https://acme.tn/jobs"}}, "", down, true},
		{"AI down, guessed domain", db.LogoHints{}, "acme.tn", down, false},
		{"AI refuses the image", db.LogoHints{Links: []string{"https://acme.tn/jobs"}}, "", func(ai.LogoCheckRequest) (bool, error) { return false, errors.New("ai-api refused the image") }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := newFakeLogoAuto()
			repo.hints = tc.hints
			search := &fakeLogoSearch{guess: tc.guess, images: map[string][]logos.Candidate{"acme.tn": {site(t, 128)}}}
			svc := newTestLogoFinder(repo, &fakeLogoBooks{}, search, nil, &fakeLogoAI{check: tc.check})
			_, apiErr := svc.Find(context.Background(), "Acme")
			if tc.saved {
				require.Nil(t, apiErr)
				assert.Equal(t, logos.SourceSite, repo.sources["acme"])
				return
			}
			require.NotNil(t, apiErr)
			assert.Empty(t, repo.saved)
			if tc.name == "AI down, guessed domain" {
				assert.Equal(t, http.StatusServiceUnavailable, apiErr.Code)
				assert.Empty(t, repo.tries, "ai-api was down: no miss, the company keeps its turn")
				return
			}
			assert.Equal(t, http.StatusNotFound, apiErr.Code)
			assert.Equal(t, 1, repo.tries["acme"], "the miss is recorded")
			assert.Equal(t, logos.SourceSite, repo.last["acme"])
		})
	}
}

func TestChecksAreBounded(t *testing.T) {
	repo := newFakeLogoAuto()
	repo.hints.Links = []string{"https://acme.tn/"}
	var many []logos.Candidate
	for range 10 {
		many = append(many, site(t, 100))
	}
	a := &fakeLogoAI{check: func(ai.LogoCheckRequest) (bool, error) { return false, nil }}
	svc := newTestLogoFinder(repo, &fakeLogoBooks{}, &fakeLogoSearch{images: map[string][]logos.Candidate{"acme.tn": many}}, nil, a)
	_, apiErr := svc.Find(context.Background(), "Acme")
	require.NotNil(t, apiErr)
	assert.Len(t, a.checks, maxLogoChecks)
}

func TestAdminLogoIsNeverReplaced(t *testing.T) {
	repo := newFakeLogoAuto()
	repo.sources["acme"] = logoSourceAdmin
	repo.hints.Links = []string{"https://acme.tn/"}
	search := &fakeLogoSearch{images: map[string][]logos.Candidate{"acme.tn": {site(t, 128)}}}
	svc := newTestLogoFinder(repo, &fakeLogoBooks{}, search, nil, &fakeLogoAI{})

	_, apiErr := svc.Find(context.Background(), "Acme")
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusConflict, apiErr.Code)
	assert.Empty(t, search.domains)
	assert.Equal(t, logoSourceAdmin, repo.sources["acme"])
	assert.Equal(t, []string{"acme"}, repo.done, "an admin logo ends the search")

	// Uploaded while the search ran: the store refuses, the admin logo stays.
	_, _, err := svc.save(context.Background(), "acme", "Acme", pngOf(t, 100, 100), logos.SourceSite)
	assert.ErrorIs(t, err, errAdminLogo)
	assert.Empty(t, repo.saved)

	// A found logo is replaced by a newer found one.
	repo.sources["acme"] = logos.SourceIconService
	_, apiErr = svc.Find(context.Background(), "Acme")
	require.Nil(t, apiErr)
	assert.Equal(t, logos.SourceSite, repo.sources["acme"])
}

func TestMissesWaitLonger(t *testing.T) {
	repo := newFakeLogoAuto()
	repo.tries["acme"] = 2
	svc := newTestLogoFinder(repo, &fakeLogoBooks{}, &fakeLogoSearch{}, nil, &fakeLogoAI{})
	_, apiErr := svc.Find(context.Background(), "Acme")
	assert.Equal(t, http.StatusNotFound, apiErr.Code)
	assert.Equal(t, 3, repo.tries["acme"], "the next turn is computed by the store (integration test)")
}

func TestFill(t *testing.T) {
	repo := newFakeLogoAuto()
	repo.hints.Links = []string{"https://acme.tn/"}
	repo.due = []db.LogoAttempt{{CompanyKey: "acme", Company: "Acme"}, {CompanyKey: "zeta", Company: "Zeta"}}
	search := &fakeLogoSearch{images: map[string][]logos.Candidate{"acme.tn": {site(t, 128)}}}
	svc := newTestLogoFinder(repo, &fakeLogoBooks{}, search, nil, &fakeLogoAI{check: func(r ai.LogoCheckRequest) (bool, error) {
		return r.Company == "Acme", nil
	}})

	res, err := svc.fill(context.Background(), 7)
	require.NoError(t, err)
	assert.Equal(t, 7, repo.dueLimit)
	assert.Equal(t, logoClaimHold, repo.hold)
	assert.Equal(t, 2, res.Tried)
	assert.Equal(t, 1, res.Found)
	assert.Equal(t, 1, repo.tries["zeta"])

	started, apiErr := svc.StartFill(0)
	require.Nil(t, apiErr)
	assert.True(t, started.Started)
	assert.Equal(t, defaultLogoFill, repo.dueLimit)
	assert.False(t, svc.filling.Load(), "the batch ended")

	svc.filling.Store(true)
	started, apiErr = svc.StartFill(5)
	require.Nil(t, apiErr)
	assert.False(t, started.Started, "a batch is already running")
	assert.Equal(t, defaultLogoFill, repo.dueLimit, "no second batch")
	svc.filling.Store(false)

	for _, n := range []int{-1, 51} {
		_, apiErr = svc.StartFill(n)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	}
}

func TestEnqueueAndBookRead(t *testing.T) {
	repo := newFakeLogoAuto()
	repo.sources["safran"] = logoSourceAdmin
	svc := newTestLogoFinder(repo, &fakeLogoBooks{}, &fakeLogoSearch{}, nil, &fakeLogoAI{})
	svc.Enqueue(context.Background(), []string{" Acme  Group ", "ACME GROUP", "", "Safran"})
	assert.Equal(t, map[string]string{"acme group": "Acme Group"}, repo.queued, "one entry a company; a company with a logo is not queued")

	repo = newFakeLogoAuto()
	repo.hints.BookID = "other"
	a := &fakeLogoAI{locate: func(ai.LogoLocateRequest) (*ai.LogoBox, error) {
		return &ai.LogoBox{Found: true, Box: [4]int{0, 0, 500, 500}}, nil
	}}
	svc = newTestLogoFinder(repo, &fakeLogoBooks{book: &db.Book{ID: "b1", Company: "Novapay"}, pdf: testpdf.Build("x")}, &fakeLogoSearch{},
		&fakeCover{page: pngOf(t, 400, 400)}, a)
	svc.BookRead("b1")
	assert.Equal(t, logos.SourceBookCover, repo.sources["novapay"])
	assert.Empty(t, repo.queued, "found: off the queue")
}

func TestFindValidatesTheCompany(t *testing.T) {
	svc := newTestLogoFinder(newFakeLogoAuto(), &fakeLogoBooks{}, &fakeLogoSearch{}, nil, &fakeLogoAI{})
	for _, c := range []string{"", "   ", string(bytes.Repeat([]byte("a"), 201))} {
		_, apiErr := svc.Find(context.Background(), c)
		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadRequest, apiErr.Code)
	}
}

func TestQueueLogosIsOptional(t *testing.T) {
	queueLogos(context.Background(), nil, "Acme")
	repo := newFakeLogoAuto()
	queueLogos(context.Background(), newTestLogoFinder(repo, nil, nil, nil, nil), "Acme")
	assert.Equal(t, "Acme", repo.queued["acme"])
}

// queueSpy records the companies queued for a logo search.
type queueSpy struct{ companies []string }

func (q *queueSpy) Enqueue(_ context.Context, companies []string) {
	q.companies = append(q.companies, companies...)
}

func TestIngestQueuesTheCompaniesOfNewOffers(t *testing.T) {
	repo := &mocks.JobRepository{UpsertFn: func(_ context.Context, j *db.Job) (bool, bool, error) {
		return j.Title != "Known", j.Title == "Known", nil
	}}
	q := &queueSpy{}
	svc := newSvc(repo)
	svc.logos = q
	_, apiErr := svc.IngestJobs(context.Background(), api.IngestJobsRequest{Source: "jobbot", Jobs: []api.IngestJobItem{
		{Title: "New", Company: "Acme", SourceURL: "https://x.io/1"},
		{Title: "Known", Company: "Zeta", SourceURL: "https://x.io/2"},
	}})
	require.Nil(t, apiErr)
	assert.Equal(t, []string{"Acme"}, q.companies)
}

func TestACancelledSearchIsNoMiss(t *testing.T) {
	repo := newFakeLogoAuto()
	repo.hints.Links = []string{"https://acme.tn/"}
	ctx, cancel := context.WithCancel(context.Background())
	search := &fakeLogoSearch{onFind: cancel}
	svc := newTestLogoFinder(repo, &fakeLogoBooks{}, search, nil, &fakeLogoAI{})

	_, err := svc.attempt(ctx, "acme", "Acme", "")
	assert.ErrorIs(t, err, context.Canceled)
	assert.Empty(t, repo.tries, "not counted as a miss")
	assert.Equal(t, []string{"acme.tn"}, search.domains, "the guess is not tried either")

	_, apiErr := svc.Find(ctx, "Acme")
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusInternalServerError, apiErr.Code)
	assert.Empty(t, repo.tries)
}

func TestAFailedSearchKeepsItsTurn(t *testing.T) {
	repo := newFakeLogoAuto()
	repo.hintsErr = errors.New("db down")
	repo.due = []db.LogoAttempt{{CompanyKey: "acme", Company: "Acme"}}
	svc := newTestLogoFinder(repo, &fakeLogoBooks{}, &fakeLogoSearch{}, nil, &fakeLogoAI{})
	res, err := svc.fill(context.Background(), 5)
	require.NoError(t, err)
	assert.Equal(t, 1, res.Tried)
	assert.Empty(t, repo.tries, "no miss: the claimed turn (an hour later) stays")
	assert.Empty(t, repo.done)
}

func TestCheckerRejectsWhenTheSearchIsCancelled(t *testing.T) {
	a := &fakeLogoAI{check: func(ai.LogoCheckRequest) (bool, error) { return false, ai.ErrUnavailable }}
	svc := newTestLogoFinder(newFakeLogoAuto(), &fakeLogoBooks{}, &fakeLogoSearch{}, nil, a)
	var last string
	down := false
	trusted := domainHint{domain: "acme.tn", trusted: true}
	assert.True(t, svc.checker(context.Background(), "Acme", trusted, &last, &down)(site(t, 100)), "a real outage: trusted")
	assert.False(t, down, "a trusted domain needs no retry")
	guessed := domainHint{domain: "acme.com"}
	assert.False(t, svc.checker(context.Background(), "Acme", guessed, &last, &down)(site(t, 100)))
	assert.True(t, down, "a guessed domain unchecked is retried later")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	down = false
	assert.False(t, svc.checker(ctx, "Acme", trusted, &last, &down)(site(t, 100)), "cancelled: nothing unchecked is kept")
	assert.False(t, svc.checker(ctx, "Acme", guessed, &last, &down)(site(t, 100)))
	assert.False(t, down, "cancelled is not an outage")
}

func TestHugeCoverIsRefused(t *testing.T) {
	a := &fakeLogoAI{locate: func(ai.LogoLocateRequest) (*ai.LogoBox, error) {
		t.Error("a cover too large is not sent")
		return nil, nil
	}}
	svc := newTestLogoFinder(newFakeLogoAuto(), &fakeLogoBooks{}, &fakeLogoSearch{}, &fakeCover{page: pngOf(t, 2100, 2000)}, a)
	assert.Nil(t, svc.coverLogo(context.Background(), "Acme", []byte("%PDF")))
}

func TestOwnSiteIsNeverTheCompany(t *testing.T) {
	repo := newFakeLogoAuto()
	// A book topic's link is its page on the app; the offer link names the company.
	repo.hints.Links = []string{"https://9itchi-pfe.com/offres/1", "https://www.acme.tn/jobs"}
	search := &fakeLogoSearch{images: map[string][]logos.Candidate{"9itchi-pfe.com": {site(t, 128)}, "acme.tn": {site(t, 128)}}}
	svc := newTestLogoFinder(repo, &fakeLogoBooks{}, search, nil, &fakeLogoAI{})
	svc.site = siteDomain("https://9itchi-pfe.com")

	_, apiErr := svc.Find(context.Background(), "Acme")
	require.Nil(t, apiErr)
	assert.NotContains(t, search.domains, "9itchi-pfe.com")
	assert.Contains(t, search.domains, "acme.tn")
}

func TestSiteDomain(t *testing.T) {
	assert.Equal(t, "9itchi-pfe.com", siteDomain("https://www.9itchi-pfe.com/"))
	assert.Equal(t, "", siteDomain("http://localhost:3000"))
	assert.Equal(t, "", siteDomain(""))
}
