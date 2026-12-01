package feeds

import (
	"context"
	"net/http"
	"strings"
)

// theirStackLimit bounds the jobs of one run: TheirStack charges one credit per job returned.
const theirStackLimit = 10

// theirStack reads POST https://api.theirstack.com/v1/jobs/search (Bearer Key), one job title x country per run,
// offers of the last 30 days. Calls is the credits spent (jobs returned).
type theirStack struct {
	r                  *Reader
	keys               boardKeys
	queries, countries []string
}

func newTheirStack(c BoardConfig, r *Reader) Board {
	countries := supported(c.Countries, func(s string) bool { return len(s) == 2 })
	keys := boardKeys{kind: TheirStack, env: c.Key, token: c.Token}
	if !keys.set() || len(c.Queries) == 0 || len(countries) == 0 {
		return nil
	}
	return &theirStack{r: r, keys: keys, queries: c.Queries, countries: countries}
}

func (b *theirStack) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	query, country, next := rotation(b.queries, b.countries, cursor)
	body := map[string]any{"job_title_or": []string{query}, "job_country_code_or": []string{strings.ToUpper(country)},
		"posted_at_max_age_days": 30, "limit": theirStackLimit, "page": 0}
	var res struct {
		Data []struct {
			JobTitle      string `json:"job_title"`
			URL           string `json:"url"`
			FinalURL      string `json:"final_url"`
			Description   string `json:"description"`
			DatePosted    string `json:"date_posted"`
			Remote        bool   `json:"remote"`
			Location      string `json:"location"`
			Company       string `json:"company"`
			CompanyObject struct {
				Name string `json:"name"`
			} `json:"company_object"`
			Locations []struct {
				DisplayName string `json:"display_name"`
			} `json:"locations"`
			EmploymentStatuses []string `json:"employment_statuses"`
		} `json:"data"`
	}
	key, err := b.keys.call(func(key string) error {
		header := http.Header{"Authorization": {"Bearer " + key}}
		return b.r.sendJSON(ctx, http.MethodPost, b.r.TheirStackBase+"/v1/jobs/search", header, body, &res)
	})
	if err != nil {
		return BoardResult{}, err
	}
	out := make([]Posting, 0, len(res.Data))
	for _, j := range res.Data {
		company := j.CompanyObject.Name
		if company == "" {
			company = j.Company
		}
		locs := []string{", "}
		for _, l := range j.Locations {
			locs = append(locs, l.DisplayName)
		}
		loc := join(locs...)
		if loc == "" {
			loc = j.Location
		}
		link := j.FinalURL
		if link == "" {
			link = j.URL
		}
		out = append(out, Posting{Title: j.JobTitle, Company: company, Location: loc, URL: link,
			Text: Text(j.Description), PostedAt: parseTime(j.DatePosted), Remote: j.Remote,
			Contract: strings.Join(j.EmploymentStatuses, ", "), Source: "TheirStack"})
	}
	return BoardResult{Postings: out, Next: next, Calls: len(res.Data), Key: key}, nil
}

// HasKey tells whether the board has a key now (BoardSet.Enabled).
func (b *theirStack) HasKey() bool { return b.keys.HasKey() }
