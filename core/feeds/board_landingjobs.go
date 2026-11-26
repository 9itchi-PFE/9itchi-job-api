package feeds

import (
	"context"
	"net/url"
	"strings"
)

func init() {
	Boards[LandingJobs] = func(_ BoardConfig, r *Reader) Board {
		return &landingJobs{r: r, url: "https://landing.jobs/api/v1/jobs"}
	}
}

// landingJobs reads https://landing.jobs/api/v1/jobs: the latest offers (Portugal and Europe, first page only).
type landingJobs struct {
	r   *Reader
	url string
}

func (b *landingJobs) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	var rows []struct {
		Title        string `json:"title"`
		URL          string `json:"url"`
		Type         string `json:"type"`
		Remote       bool   `json:"remote"`
		PublishedAt  string `json:"published_at"`
		Role         string `json:"role_description"`
		Requirements string `json:"main_requirements"`
		NiceToHave   string `json:"nice_to_have"`
		Perks        string `json:"perks"`
		Locations    []struct {
			City        string `json:"city"`
			CountryCode string `json:"country_code"`
		} `json:"locations"`
	}
	if err := b.r.getJSON(ctx, b.url, &rows); err != nil {
		return BoardResult{}, err
	}
	out := make([]Posting, 0, len(rows))
	for _, j := range rows {
		places := make([]string, 0, len(j.Locations))
		for _, l := range j.Locations {
			places = append(places, join(", ", l.City, l.CountryCode))
		}
		out = append(out, Posting{Title: j.Title, Company: landingCompany(j.URL), Location: strings.Join(places, "; "),
			URL: j.URL, Text: join(Text(j.Role), Text(j.Requirements), Text(j.NiceToHave), Text(j.Perks)),
			PostedAt: parseTime(j.PublishedAt), Remote: j.Remote, Contract: j.Type, Source: "Landing.jobs"})
	}
	return BoardResult{Postings: out, Next: cursor}, nil
}

// landingCompany is the company of an offer URL (https://landing.jobs/at/{company}/{offer}): the feed has no company name.
func landingCompany(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 3 || parts[0] != "at" {
		return ""
	}
	return strings.ReplaceAll(parts[1], "-", " ")
}
