package feeds

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// serveFixture serves testdata/{file} at path (a real response, trimmed), and robots.txt when given.
func serveFixture(t *testing.T, path, file, robots string) *httptest.Server {
	body, err := os.ReadFile("testdata/" + file)
	require.NoError(t, err)
	mux := http.NewServeMux()
	if robots != "" {
		mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(robots)) })
	}
	mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "9itchibot/1.0 (+test)", r.Header.Get("User-Agent"))
		_, _ = w.Write(body)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestFreeBoards(t *testing.T) {
	type want struct {
		title, company, location, url, contract, source, posted, text string
		remote                                                        bool
	}
	cases := []struct {
		kind, path, file string
		build            func(r *Reader, url string) Board
		n, at            int
		want             want
	}{
		{RemoteOK, "/api", "remoteok.json", func(r *Reader, u string) Board { return &remoteOK{r: r, url: u} }, 2, 0, want{
			"Commercial Manager - Europe", "Lyra Health", "UK Only",
			"https://remoteOK.com/remote-jobs/remote-commercial-manager-europe-lyra-health-1138149", "sales", "Remote OK",
			"2026-11-25", "About Lyra\n\nLyra Health", true}},
		{Remotive, "/api/remote-jobs", "remotive.json", func(r *Reader, u string) Board { return &remotive{r: r, url: u} }, 2, 0, want{
			"WordPress Theme & Plugin Developer", "Steward Web Development", "Americas, LATAM, Canada, USA timezones",
			"https://remotive.com/remote-jobs/software-development/wordpress-theme-plugin-developer-2091179", "contract", "Remotive",
			"2026-11-24", "About the Role", true}},
		{Himalayas, "/jobs/api", "himalayas.json", func(r *Reader, u string) Board { return &himalayas{r: r, url: u} }, 2, 0, want{
			"Electrical Designer - Traffic Signal Design", "SYSTRA", "Canada",
			"https://himalayas.app/companies/systra/jobs/electrical-designer-traffic-signal-design?utm_source=api", "Full Time",
			"Himalayas", "2026-11-26", "SYSTRA Canada is part of the SYSTRA group", true}},
		{Jobicy, "/api/v2/remote-jobs", "jobicy.json", func(r *Reader, u string) Board { return &jobicy{r: r, url: u} }, 2, 1, want{
			"Agent Engineer - US Remote", "TRM Labs", "USA", "https://jobicy.com/jobs/164452-agent-engineer-us-remote", "Full-Time",
			"Jobicy", "2026-11-26", "Build a Safer World.", true}},
		{Arbeitnow, "/api/job-board-api", "arbeitnow.json", func(r *Reader, u string) Board { return &arbeitnow{r: r, url: u} }, 2, 0, want{
			"Praktikant:in - CFO Office (m/w/d)", "1KOMMA5˚", "Hamburg",
			"https://www.arbeitnow.com/jobs/companies/1komma50/praktikantin-cfo-office-hamburg-323830",
			"Praktikum, internship, berufseinstieg", "Arbeitnow", "2026-11-26", "1KOMMA5°", false}},
		{LandingJobs, "/api/v1/jobs", "landingjobs.json", func(r *Reader, u string) Board { return &landingJobs{r: r, url: u} }, 2, 1, want{
			"(Senior) Data Engineer", "ki performance", "Munich, DE; Lisbon, PT; Cologne, DE",
			"https://landing.jobs/at/ki-performance/senior-data-engineer-in-multiple-locations", "Full-time", "Landing.jobs",
			"2026-03-17", "As a (Senior) Data Engineer", false}},
		{WeWorkRemotely, "/remote-jobs.rss", "weworkremotely.rss", func(r *Reader, u string) Board { return &weWorkRemotely{r: r, url: u} }, 2, 0, want{
			"Product Marketing - Agents", "ElevenLabs", "USA Only",
			"https://weworkremotely.com/remote-jobs/elevenlabs-product-marketing-agents-1", "Full-Time", "We Work Remotely",
			"2026-11-26", "Headquarters: United States", true}},
		{Tanitjobs, "/jobs/", "tanitjobs.html", func(r *Reader, u string) Board { return &tanitjobs{r: r, url: u} }, 2, 1, want{
			"Hôte / Hôtesse d’accueil (H/F) – école de langues et centre d’examens ÖSD / ECL, poste immédiat | Les Berges du Lac 1",
			"Société allemande", "Les Berges du Lac 1, Tunis, Tunisie",
			"https://www.tanitjobs.com/job/2079014/hôte-hôtesse-d-accueil-h-f-école-de-langues-et-centre-d-examens-ösd-ecl-poste-immédiat-les-berges-du-lac-1/",
			"CDI", "", "2026-11-26", "GIFED (German Institute for Education)", false}},
		{Keejob, "/offres-emploi/", "keejob.html", func(r *Reader, u string) Board { return &keejob{r: r, url: u} }, 2, 1, want{
			"Responsable Fabrication (France)", "PARTNER RECRUITMENT", "France",
			"{srv}/offres-emploi/249601/responsable-fabrication-france/", "CDI", "", "2026-11-26",
			"Nous recrutons pour le compte de notre client", false}},
	}
	for _, c := range cases {
		t.Run(c.kind, func(t *testing.T) {
			require.NotNil(t, Boards[c.kind], "registered")
			assert.NotNil(t, Boards[c.kind](BoardConfig{}, NewReader("test")), "no key needed")

			srv := serveFixture(t, c.path, c.file, "")
			r := NewReader("9itchibot/1.0 (+test)")
			r.Delay = 0
			res, err := c.build(r, srv.URL+c.path).Fetch(context.Background(), 3)
			require.NoError(t, err)
			assert.Equal(t, 3, res.Next, "one page: the cursor stays")
			assert.Zero(t, res.Calls, "free board")
			require.Len(t, res.Postings, c.n)
			p := res.Postings[c.at]
			posted := ""
			if p.PostedAt != nil {
				posted = p.PostedAt.Format("2006-01-02")
			}
			got := want{p.Title, p.Company, p.Location, p.URL, p.Contract, p.Source, posted, "", p.Remote}
			assert.True(t, strings.HasPrefix(p.Text, c.want.text), "text %q", p.Text)
			c.want.text, c.want.url = "", strings.ReplaceAll(c.want.url, "{srv}", srv.URL)
			assert.Equal(t, c.want, got)
			for _, p := range res.Postings {
				assert.NotContains(t, p.Text, "<", "plain text")
			}
		})
	}
}

func TestBoardListingRobots(t *testing.T) {
	srv := serveFixture(t, "/blocked/", "tanitjobs.html", "User-agent: *\nDisallow: /blocked/\n")
	r := NewReader("9itchibot/1.0 (+test)")
	_, err := (&tanitjobs{r: r, url: srv.URL + "/blocked/"}).Fetch(context.Background(), 0)
	assert.ErrorIs(t, err, ErrBlocked)
	_, err = (&keejob{r: r, url: srv.URL + "/blocked/"}).Fetch(context.Background(), 0)
	assert.ErrorIs(t, err, ErrBlocked)
}

func TestFreeBoardErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			_, _ = w.Write([]byte("<html>maintenance</html>"))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	t.Cleanup(srv.Close)
	r := NewReader("9itchibot/1.0 (+test)")
	_, err := (&remotive{r: r, url: srv.URL + "/limited"}).Fetch(context.Background(), 0)
	assert.True(t, errors.Is(err, ErrRateLimited))
	_, err = (&remoteOK{r: r, url: srv.URL + "/bad"}).Fetch(context.Background(), 0)
	assert.Error(t, err)
	_, err = (&weWorkRemotely{r: r, url: srv.URL + "/limited"}).Fetch(context.Background(), 0)
	assert.True(t, errors.Is(err, ErrRateLimited))
}
