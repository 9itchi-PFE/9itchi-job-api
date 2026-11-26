package feeds

import (
	"context"
	"strings"
)

func init() {
	Boards[Jobicy] = func(_ BoardConfig, r *Reader) Board {
		return &jobicy{r: r, url: "https://jobicy.com/api/v2/remote-jobs"}
	}
}

// jobicy reads https://jobicy.com/api/v2/remote-jobs: the latest remote offers. Its notice asks to credit Jobicy with a
// link to the offer and to apply on the offer URL.
type jobicy struct {
	r   *Reader
	url string
}

func (b *jobicy) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	var res struct {
		Jobs []struct {
			Title       string   `json:"jobTitle"`
			Company     string   `json:"companyName"`
			Geo         string   `json:"jobGeo"`
			URL         string   `json:"url"`
			JobType     []string `json:"jobType"`
			PubDate     string   `json:"pubDate"`
			Description string   `json:"jobDescription"`
		} `json:"jobs"`
	}
	if err := b.r.getJSON(ctx, b.url, &res); err != nil {
		return BoardResult{}, err
	}
	out := make([]Posting, 0, len(res.Jobs))
	for _, j := range res.Jobs {
		out = append(out, Posting{Title: j.Title, Company: j.Company, Location: j.Geo, URL: j.URL, Text: Text(j.Description),
			PostedAt: parseTime(j.PubDate), Remote: true, Contract: strings.Join(j.JobType, ", "), Source: "Jobicy"})
	}
	return BoardResult{Postings: out, Next: cursor}, nil
}
