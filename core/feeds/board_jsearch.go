package feeds

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// jsearchFrench lists the countries whose offers JSearch should return in French (else English): without a language,
// it answers in the language Google guesses (Arabic for Tunisia, contract and place included).
var jsearchFrench = map[string]bool{"tn": true, "fr": true, "be": true, "ch": true, "ma": true, "dz": true, "lu": true}

// jsearch reads JSearch (Google for Jobs) from OpenWebNinja, GET https://api.openwebninja.com/jsearch/search-v2
// (X-API-Key = Key), one query x country per run, offers of the last month. Source is the site JSearch found the offer on.
type jsearch struct {
	r                  *Reader
	keys               boardKeys
	queries, countries []string
}

func newJSearch(c BoardConfig, r *Reader) Board {
	countries := supported(c.Countries, func(s string) bool { return len(s) == 2 })
	keys := boardKeys{kind: JSearch, env: c.Key, token: c.Token}
	if !keys.set() || len(c.Queries) == 0 || len(countries) == 0 {
		return nil
	}
	return &jsearch{r: r, keys: keys, queries: c.Queries, countries: countries}
}

func (b *jsearch) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	query, country, next := rotation(b.queries, b.countries, cursor)
	language := "en"
	if jsearchFrench[country] {
		language = "fr"
	}
	q := url.Values{"query": {query}, "country": {country}, "language": {language}, "date_posted": {"month"},
		"num_pages": {"1"}}
	var res struct {
		Data struct {
			Jobs []struct {
				JobTitle          string `json:"job_title"`
				EmployerName      string `json:"employer_name"`
				JobPublisher      string `json:"job_publisher"`
				JobApplyLink      string `json:"job_apply_link"`
				JobDescription    string `json:"job_description"`
				JobLocation       string `json:"job_location"`
				JobCity           string `json:"job_city"`
				JobCountry        string `json:"job_country"`
				JobPostedAt       string `json:"job_posted_at_datetime_utc"`
				JobPostedAtUnix   int64  `json:"job_posted_at_timestamp"`
				JobEmploymentType string `json:"job_employment_type"`
				JobIsRemote       bool   `json:"job_is_remote"`
			} `json:"jobs"`
		} `json:"data"`
	}
	key, err := b.keys.call(func(key string) error {
		header := http.Header{"X-API-Key": {key}}
		return b.r.sendJSON(ctx, http.MethodGet, b.r.JSearchBase+"/jsearch/search-v2?"+q.Encode(), header, nil, &res)
	})
	if err != nil {
		return BoardResult{Calls: called(key), Key: key}, err
	}
	out := make([]Posting, 0, len(res.Data.Jobs))
	for _, j := range res.Data.Jobs {
		// The location may end with "• via Keejob": the publisher is already the source.
		loc, _, _ := strings.Cut(j.JobLocation, "•")
		loc = strings.TrimSpace(loc)
		if loc == "" {
			loc = join(", ", j.JobCity, j.JobCountry)
		}
		source := strings.TrimSpace(j.JobPublisher)
		if source == "" {
			source = "JSearch"
		}
		posted := parseTime(j.JobPostedAt)
		if posted == nil && j.JobPostedAtUnix > 0 {
			t := time.Unix(j.JobPostedAtUnix, 0).UTC()
			posted = &t
		}
		out = append(out, Posting{Title: j.JobTitle, Company: j.EmployerName, Location: loc, URL: j.JobApplyLink,
			Text: Text(j.JobDescription), PostedAt: posted, Remote: j.JobIsRemote,
			Contract: j.JobEmploymentType, Source: source})
	}
	return BoardResult{Postings: out, Next: next, Calls: 1, Key: key}, nil
}

// HasKey tells whether the board has a key now (BoardSet.Enabled).
func (b *jsearch) HasKey() bool { return b.keys.HasKey() }
