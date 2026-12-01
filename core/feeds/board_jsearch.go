package feeds

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

const jsearchHost = "jsearch.p.rapidapi.com"

// jsearch reads RapidAPI JSearch (Google for Jobs) https://jsearch.p.rapidapi.com/search (X-RapidAPI-Key = Key),
// one query x country per run, offers of the last month. Source is the site JSearch found the offer on.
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
	q := url.Values{"query": {query}, "country": {country}, "date_posted": {"month"}, "page": {"1"}, "num_pages": {"1"}}
	var res struct {
		Data []struct {
			JobTitle          string `json:"job_title"`
			EmployerName      string `json:"employer_name"`
			JobPublisher      string `json:"job_publisher"`
			JobApplyLink      string `json:"job_apply_link"`
			JobDescription    string `json:"job_description"`
			JobLocation       string `json:"job_location"`
			JobCity           string `json:"job_city"`
			JobCountry        string `json:"job_country"`
			JobPostedAt       string `json:"job_posted_at_datetime_utc"`
			JobEmploymentType string `json:"job_employment_type"`
			JobIsRemote       bool   `json:"job_is_remote"`
		} `json:"data"`
	}
	key, err := b.keys.call(func(key string) error {
		header := http.Header{"X-RapidAPI-Key": {key}, "X-RapidAPI-Host": {jsearchHost}}
		return b.r.sendJSON(ctx, http.MethodGet, b.r.JSearchBase+"/search?"+q.Encode(), header, nil, &res)
	})
	if err != nil {
		return BoardResult{Calls: called(key), Key: key}, err
	}
	out := make([]Posting, 0, len(res.Data))
	for _, j := range res.Data {
		loc := j.JobLocation
		if loc == "" {
			loc = join(", ", j.JobCity, j.JobCountry)
		}
		source := strings.TrimSpace(j.JobPublisher)
		if source == "" {
			source = "JSearch"
		}
		out = append(out, Posting{Title: j.JobTitle, Company: j.EmployerName, Location: loc, URL: j.JobApplyLink,
			Text: Text(j.JobDescription), PostedAt: parseTime(j.JobPostedAt), Remote: j.JobIsRemote,
			Contract: j.JobEmploymentType, Source: source})
	}
	return BoardResult{Postings: out, Next: next, Calls: 1, Key: key}, nil
}

// HasKey tells whether the board has a key now (BoardSet.Enabled).
func (b *jsearch) HasKey() bool { return b.keys.HasKey() }
