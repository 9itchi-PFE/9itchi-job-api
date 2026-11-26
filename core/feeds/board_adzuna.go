package feeds

import (
	"context"
	"fmt"
	"net/url"
	"slices"
)

// adzunaCountries are the countries Adzuna serves (no Tunisia): others are skipped in the rotation.
var adzunaCountries = []string{"at", "au", "be", "br", "ca", "ch", "de", "es", "fr", "gb", "in", "it", "mx", "nl", "nz", "pl",
	"sg", "us", "za"}

// adzuna reads https://api.adzuna.com/v1/api/jobs/{country}/search/1 (app_id = ID, app_key = Key), one query x
// country per run. Descriptions are snippets.
type adzuna struct {
	r                  *Reader
	id, key            string
	queries, countries []string
}

func newAdzuna(c BoardConfig, r *Reader) Board {
	countries := supported(c.Countries, func(s string) bool { return slices.Contains(adzunaCountries, s) })
	if c.Key == "" || c.ID == "" || len(c.Queries) == 0 || len(countries) == 0 {
		return nil
	}
	return &adzuna{r: r, id: c.ID, key: c.Key, queries: c.Queries, countries: countries}
}

func (b *adzuna) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	query, country, next := rotation(b.queries, b.countries, cursor)
	q := url.Values{"app_id": {b.id}, "app_key": {b.key}, "what": {query}, "results_per_page": {"50"},
		"max_days_old": {"30"}, "content-type": {"application/json"}}
	var res struct {
		Results []struct {
			Title       string `json:"title"`
			Description string `json:"description"`
			RedirectURL string `json:"redirect_url"`
			Created     string `json:"created"`
			Company     struct {
				DisplayName string `json:"display_name"`
			} `json:"company"`
			Location struct {
				DisplayName string `json:"display_name"`
			} `json:"location"`
			ContractType string `json:"contract_type"`
			ContractTime string `json:"contract_time"`
		} `json:"results"`
	}
	raw := fmt.Sprintf("%s/v1/api/jobs/%s/search/1?%s", b.r.AdzunaBase, country, q.Encode())
	if err := b.r.getJSON(ctx, raw, &res); err != nil {
		return BoardResult{Calls: 1}, err
	}
	out := make([]Posting, 0, len(res.Results))
	for _, j := range res.Results {
		out = append(out, Posting{Title: Text(j.Title), Company: j.Company.DisplayName, Location: j.Location.DisplayName,
			URL: j.RedirectURL, Text: Text(j.Description), PostedAt: parseTime(j.Created),
			Contract: join(", ", j.ContractType, j.ContractTime), Source: "Adzuna"})
	}
	return BoardResult{Postings: out, Next: next, Calls: 1}, nil
}
