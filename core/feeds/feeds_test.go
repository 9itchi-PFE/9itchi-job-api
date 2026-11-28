package feeds

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDetect(t *testing.T) {
	cases := map[string][2]string{
		"https://jobs.lever.co/acme":                             {Lever, "acme"},
		"https://jobs.eu.lever.co/instadeep/745e1fb2":            {LeverEU, "instadeep"},
		"https://job-boards.greenhouse.io/sesamm/jobs/5579":      {Greenhouse, "sesamm"},
		"https://boards.greenhouse.io/acme":                      {Greenhouse, "acme"},
		"https://primatec.recruitee.com/o/end-of-studies":        {Recruitee, "primatec"},
		"https://apply.workable.com/think-it/":                   {Workable, "think-it"},
		"https://careers.smartrecruiters.com/SegulaTechnologies": {SmartRecruiters, "SegulaTechnologies"},
		"https://smartrecruiters.com/SegulaTechnologies/7440":    {SmartRecruiters, "SegulaTechnologies"},
		"https://career.medius.com/jobs":                         {Page, ""},
		"https://jobs.lever.co/":                                 {Page, ""},
		"not a url":                                              {Page, ""},
	}
	for in, want := range cases {
		k, b := Detect(in)
		assert.Equal(t, want, [2]string{k, b}, in)
	}
}

func TestText(t *testing.T) {
	assert.Equal(t, "Sujet\n\n- C++\n- Linux\n\nFin &", Text("<h3>Sujet</h3><ul><li>C++</li><li> Linux </li></ul><p>Fin &amp;</p><script>alert(1)</script>"))
	assert.Equal(t, "plain text", Text("  plain   text "))
}

func TestInPlaces(t *testing.T) {
	keep := InPlaces([]string{"Tunis", "Sfax"})
	assert.True(t, keep("Les Berges du Lac, Tunis"))
	assert.True(t, keep("SFAX, Tunisia"))
	assert.True(t, keep(""), "no location: the review queue decides")
	assert.False(t, keep("London"))
	assert.True(t, InPlaces(nil)("London"))
}

// fake serves every feed the way the real services do.
func fake(t *testing.T) (*httptest.Server, *Reader, *int32) {
	var hits int32
	mux := http.NewServeMux()
	mux.HandleFunc("/v0/postings/instadeep", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "json", r.URL.Query().Get("mode"))
		assert.Equal(t, "9itchibot/1.0 (+test)", r.Header.Get("User-Agent"))
		fmt.Fprint(w, `[{"text":"Software QA Intern","hostedUrl":"https://jobs.eu.lever.co/instadeep/1","createdAt":1763942400000,
		  "categories":{"location":"Tunis","commitment":"Internship","allLocations":["Tunis"]},"descriptionPlain":"End-of-study internship.",
		  "lists":[{"text":"Requirements","content":"<li>Python</li><li>CI</li>"}],"additionalPlain":"","workplaceType":"onsite"},
		 {"text":"Research Intern","hostedUrl":"https://jobs.eu.lever.co/instadeep/2","createdAt":0,"categories":{"location":"London"},"descriptionPlain":"x"}]`)
	})
	mux.HandleFunc("/v1/boards/sesamm/jobs", func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "true", r.URL.Query().Get("content"))
		fmt.Fprint(w, `{"jobs":[{"title":"Data Intern (PFE)","absolute_url":"https://job-boards.greenhouse.io/sesamm/jobs/1","updated_at":"2026-11-20T10:00:00-05:00",
		  "location":{"name":"Tunis"},"content":"&lt;p&gt;Build &lt;strong&gt;NLP&lt;/strong&gt; pipelines.&lt;/p&gt;"}]}`)
	})
	mux.HandleFunc("/kpitengineering/api/offers/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"offers":[{"title":"End of Studies Project 2026","careers_url":"https://kpitengineering.recruitee.com/o/eosp","description":"<p>4-6 months internships</p>",
		  "requirements":"<ul><li>C</li></ul>","location":"Sfax, Sfax, Tunisia","published_at":"2026-11-01 08:00:00 UTC","remote":false,"company_name":"KPIT"}]}`)
	})
	mux.HandleFunc("/api/v1/widget/accounts/think-it", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"name":"Think-it","jobs":[{"title":"End-of-Studies Internship: DevOps","url":"https://apply.workable.com/think-it/j/1","city":"Tunis","country":"Tunisia",
		  "telecommuting":true,"published_on":"2026-11-02","description":"<p>AIOps</p>"},{"title":"Senior","url":"u","city":"Berlin","country":"Germany"}]}`)
	})
	mux.HandleFunc("/v1/companies/SegulaTechnologies/postings", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"content":[{"id":"744000032710395","name":"IT PFE Subjects","releasedDate":"2026-10-30T09:00:00.000Z","location":{"city":"Tunis","country":"tn"},"company":{"name":"SEGULA"}},
		  {"id":"1","name":"Engineer","location":{"city":"Paris","country":"fr"}}]}`)
	})
	mux.HandleFunc("/v1/companies/SegulaTechnologies/postings/744000032710395", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"postingUrl":"https://jobs.smartrecruiters.com/SegulaTechnologies/744000032710395","jobAd":{"sections":{"jobDescription":{"text":"<p>Django subjects</p>"},"qualifications":{"text":"Python"}}}}`)
	})
	mux.HandleFunc("/v1/companies/SegulaTechnologies/postings/1", func(w http.ResponseWriter, r *http.Request) {
		t.Error("a posting outside Tunisia must not be read")
	})
	// A careers site: robots.txt, a listing page with links, offer pages with and without JSON-LD.
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		fmt.Fprint(w, "User-agent: *\nDisallow: /jobs/private\nDisallow: /blocked\n\nUser-agent: OtherBot\nDisallow: /\n")
	})
	mux.HandleFunc("/careers", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><body><nav><a href="/about">About</a></nav>
		  <a href="/jobs/1-pfe-ai-agents">PFE AI agents</a><a href="/jobs/1-pfe-ai-agents#apply">again</a>
		  <a href="/jobs/2-plain">Plain</a><a href="/jobs/private-3">Hidden</a><a href="https://elsewhere.example/jobs/9">Other site</a></body></html>`)
	})
	mux.HandleFunc("/jobs/1-pfe-ai-agents", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><head><script type="application/ld+json">{"@context":"https://schema.org","@graph":[{"@type":"Organization","name":"Medius"},
		  {"@type":"JobPosting","title":"End of Studies Internship - AI Agents","description":"&lt;p&gt;LangGraph, Python&lt;/p&gt;","datePosted":"2026-11-10",
		   "validThrough":"2026-12-15","employmentType":"INTERN","hiringOrganization":{"@type":"Organization","name":"Medius"},
		   "jobLocation":{"@type":"Place","address":{"addressLocality":"Tunis","addressCountry":"TN"}}}]}</script></head><body>x</body></html>`)
	})
	mux.HandleFunc("/jobs/2-plain", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<html><head><title>Plain | Careers</title></head><body><header>Menu</header><main><h1>Stage PFE Data</h1><p>Sujet : tableaux de bord.</p></main><footer>©</footer></body></html>`)
	})
	mux.HandleFunc("/jobs/private-3", func(w http.ResponseWriter, r *http.Request) { t.Error("robots.txt disallows this page") })
	mux.HandleFunc("/blocked", func(w http.ResponseWriter, r *http.Request) { t.Error("robots.txt disallows this page") })
	mux.HandleFunc("/ld", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<script type="application/ld+json">[{"@type":"JobPosting","title":"Stage PFE Web","url":"/o/web","jobLocation":[{"address":"Sousse"}],"jobLocationType":"TELECOMMUTE"},
		  {"@type":"ItemList","itemListElement":[{"@type":"ListItem","item":{"@type":["JobPosting"],"title":"Stage PFE Mobile"}}]}]</script>`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	r := NewReader("9itchibot/1.0 (+test)")
	r.Delay = 0
	r.LeverBase, r.LeverEUBase, r.GreenhouseBase, r.WorkableBase, r.SmartRecruitersBase = srv.URL, srv.URL, srv.URL, srv.URL, srv.URL
	r.RecruiteeBase = srv.URL + "/%s"
	return srv, r, &hits
}

func TestATSFeeds(t *testing.T) {
	srv, r, _ := fake(t)
	ctx := context.Background()
	tunisia := []string{"Tunis", "Tunisia", "Sfax"}

	lever, err := r.Read(ctx, LeverEU, "instadeep", "", tunisia)
	require.NoError(t, err)
	require.Len(t, lever, 1, "London is left out")
	assert.Equal(t, "Software QA Intern", lever[0].Title)
	assert.Equal(t, "Internship\n\nEnd-of-study internship.\n\nRequirements\n\n- Python\n- CI", lever[0].Text)
	require.NotNil(t, lever[0].PostedAt)
	assert.Equal(t, 2025, lever[0].PostedAt.Year())

	gh, err := r.Read(ctx, Greenhouse, "sesamm", "", tunisia)
	require.NoError(t, err)
	require.Len(t, gh, 1)
	assert.Equal(t, "Build NLP pipelines.", gh[0].Text)
	assert.Equal(t, "2026-11-20", gh[0].PostedAt.Format("2006-01-02"))

	rc, err := r.Read(ctx, Recruitee, "kpitengineering", "", tunisia)
	require.NoError(t, err)
	require.Len(t, rc, 1)
	assert.Equal(t, "KPIT", rc[0].Company)
	assert.Equal(t, "4-6 months internships\n\n- C", rc[0].Text)
	assert.Equal(t, "2026-11-01", rc[0].PostedAt.Format("2006-01-02"))

	wk, err := r.Read(ctx, Workable, "think-it", "", tunisia)
	require.NoError(t, err)
	require.Len(t, wk, 1)
	assert.Equal(t, "Think-it", wk[0].Company)
	assert.Equal(t, "Tunis, Tunisia", wk[0].Location)
	assert.True(t, wk[0].Remote)

	sr, err := r.Read(ctx, SmartRecruiters, "SegulaTechnologies", "", tunisia)
	require.NoError(t, err)
	require.Len(t, sr, 1)
	assert.Equal(t, "Tunis, Tunisia", sr[0].Location)
	assert.Equal(t, "Django subjects\n\nPython", sr[0].Text)
	assert.Equal(t, "https://jobs.smartrecruiters.com/SegulaTechnologies/744000032710395", sr[0].URL)

	_, err = r.Read(ctx, Lever, "../etc", "", nil)
	assert.Error(t, err, "board names are checked")
	_, err = r.Read(ctx, Greenhouse, "missing", "", nil)
	assert.ErrorContains(t, err, "status 404")
	assert.NotContains(t, err.Error(), srv.URL, "errors name the host, not the full address")
	_, err = r.Read(ctx, "rss", "x", "", nil)
	assert.Error(t, err)
}

func TestPage(t *testing.T) {
	srv, r, hits := fake(t)
	ctx := context.Background()

	got, err := r.Read(ctx, Page, "", srv.URL+"/careers", nil)
	require.NoError(t, err)
	require.Len(t, got, 2, "two offer pages on the same site; the disallowed and foreign links are skipped")
	ai := got[0]
	assert.Equal(t, "End of Studies Internship - AI Agents", ai.Title)
	assert.Equal(t, "Medius", ai.Company)
	assert.Equal(t, "Tunis, TN", ai.Location)
	assert.Equal(t, "Type : INTERN\n\nLangGraph, Python\n\nDate limite : 2026-12-15", ai.Text)
	assert.Equal(t, srv.URL+"/jobs/1-pfe-ai-agents", ai.URL)
	plain := got[1]
	assert.Equal(t, "Stage PFE Data", plain.Title)
	assert.Equal(t, "Stage PFE Data\n\nSujet : tableaux de bord.", plain.Text)
	assert.EqualValues(t, 1, atomic.LoadInt32(hits), "robots.txt is read once per site")

	ld, err := r.Read(ctx, Page, "", srv.URL+"/ld", nil)
	require.NoError(t, err)
	require.Len(t, ld, 2, "JobPosting found in a list and in an ItemList")
	assert.Equal(t, srv.URL+"/o/web", ld[0].URL)
	assert.Equal(t, "Sousse", ld[0].Location)
	assert.True(t, ld[0].Remote)

	_, err = r.Read(ctx, Page, "", srv.URL+"/blocked", nil)
	assert.True(t, errors.Is(err, ErrBlocked))
	_, err = r.Read(ctx, Page, "", "ftp://x.example/jobs", nil)
	assert.True(t, errors.Is(err, ErrBadURL))
}

func TestRobots(t *testing.T) {
	rules := parseRobots(strings.Join([]string{
		"User-agent: *", "Disallow: /", "Allow: /careers", "Allow: /jobs/*/apply$",
		"", "User-agent: 9itchibot", "User-agent: other", "Disallow: /private", "Allow: /private/ok",
	}, "\n"), "9itchibot")
	assert.True(t, rules.permits("/careers"), "our own group applies, not « * »")
	assert.False(t, rules.permits("/private/x"))
	assert.True(t, rules.permits("/private/ok/1"), "the longer Allow wins")

	star := parseRobots("User-agent: *\nDisallow: /\nAllow: /careers\nAllow: /jobs/*/apply$\n", "9itchibot")
	assert.True(t, star.permits("/careers/pfe"))
	assert.False(t, star.permits("/about"))
	assert.True(t, star.permits("/jobs/12/apply"))
	assert.False(t, star.permits("/jobs/12/apply/more"))
	assert.True(t, parseRobots("", "9itchibot").permits("/anything"))
	assert.Equal(t, "9itchibot", botName("9itchiBot/1.0 (+https://9itchi.tn/bot)"))
}

func TestRobotsUnreadable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		t.Error("nothing is read when robots.txt cannot be read")
	}))
	defer srv.Close()
	r := NewReader("9itchibot/1.0")
	_, err := r.Read(context.Background(), Page, "", srv.URL+"/careers", nil)
	assert.True(t, errors.Is(err, ErrBlocked))

	missing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `<script type="application/ld+json">{"@type":"JobPosting","title":"Stage PFE"}</script>`)
	}))
	defer missing.Close()
	got, err := r.Read(context.Background(), Page, "", missing.URL+"/careers", nil)
	require.NoError(t, err, "no robots.txt allows everything")
	assert.Len(t, got, 1)
}

func TestOffer(t *testing.T) {
	var robots int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			atomic.AddInt32(&robots, 1)
			fmt.Fprint(w, "User-agent: *\nDisallow: /private\n")
		case "/ld":
			fmt.Fprint(w, `<script type="application/ld+json">[{"@type":"JobPosting","title":"Stage PFE Cloud","hiringOrganization":{"name":"Vermeg"},
			  "description":"<p>Kubernetes</p>"},{"@type":"JobPosting","title":"Second"}]</script>`)
		case "/plain":
			fmt.Fprint(w, `<html><head><title>Stage PFE Data</title></head><body><nav>Menu</nav><main><p>Sujet : tableaux de bord.</p></main></body></html>`)
		case "/empty":
			fmt.Fprint(w, `<html><body></body></html>`)
		default:
			t.Errorf("unexpected read of %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	r := newPublicReader("9itchibot/1.0", true)
	ctx := context.Background()

	p, err := r.Offer(ctx, srv.URL+"/ld#apply")
	require.NoError(t, err)
	assert.Equal(t, "Stage PFE Cloud", p.Title, "the first JobPosting")
	assert.Equal(t, "Vermeg", p.Company)
	assert.Equal(t, "Kubernetes", p.Text)

	p, err = r.Offer(ctx, srv.URL+"/plain")
	require.NoError(t, err)
	assert.Empty(t, p.Title, "no structured data: no title, the text only")
	assert.Equal(t, "Stage PFE Data\n\nSujet : tableaux de bord.", p.Text)
	assert.EqualValues(t, 2, atomic.LoadInt32(&robots), "robots.txt is read again for each link")

	_, err = r.Offer(ctx, srv.URL+"/empty")
	assert.ErrorIs(t, err, ErrNoOffer)
	_, err = r.Offer(ctx, srv.URL+"/private/x")
	assert.ErrorIs(t, err, ErrBlocked)
	_, err = r.Offer(ctx, "file:///etc/passwd")
	assert.ErrorIs(t, err, ErrBadURL)
}

func TestPublicReaderRefusesPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("a private address was read: %s", r.URL.Path)
	}))
	defer srv.Close()
	r := NewPublicReader("9itchibot/1.0")
	resp, err := r.HTTP.Get(srv.URL + "/jobs/1")
	if resp != nil {
		resp.Body.Close()
	}
	assert.ErrorIs(t, err, ErrPrivateAddress)
	_, err = r.Offer(context.Background(), srv.URL+"/jobs/1")
	assert.Error(t, err, "robots.txt cannot be read either, so nothing is")

	for _, a := range []string{"127.0.0.1:443", "10.0.0.1:443", "172.16.0.1:80", "192.168.1.1:80", "169.254.169.254:80", "100.64.0.1:443",
		"0.0.0.0:80", "0.1.2.3:80", "224.0.0.1:80", "[::1]:443", "[fd00::1]:443", "[fe80::1]:443", "[::ffff:127.0.0.1]:443", "8.8.8.8:8080"} {
		assert.ErrorIs(t, checkPublic(a), ErrPrivateAddress, a)
	}
	for _, a := range []string{"8.8.8.8:443", "196.203.0.1:80", "[2001:4860:4860::8888]:443"} {
		assert.NoError(t, checkPublic(a), a)
	}
}

func TestFetchFollowsRedirectsAndRefusesPrivateAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old":
			http.Redirect(w, r, "/icon", http.StatusFound)
		case "/icon":
			fmt.Fprint(w, "png")
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	r := newPublicReader("9itchibot/1.0", true)
	body, final, err := r.Fetch(context.Background(), srv.URL+"/old")
	require.NoError(t, err)
	assert.Equal(t, "png", string(body))
	assert.Equal(t, srv.URL+"/icon", final)
	_, _, err = r.Fetch(context.Background(), srv.URL+"/missing")
	var se *StatusError
	require.ErrorAs(t, err, &se)
	assert.Equal(t, http.StatusNotFound, se.Code)
	_, _, err = r.Fetch(context.Background(), "file:///etc/passwd")
	assert.ErrorIs(t, err, ErrBadURL)
	_, _, err = NewPublicReader("9itchibot/1.0").Fetch(context.Background(), srv.URL+"/icon")
	assert.ErrorIs(t, err, ErrPrivateAddress)
}
