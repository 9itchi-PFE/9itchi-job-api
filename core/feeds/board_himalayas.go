package feeds

import (
	"context"
	"strings"
)

func init() {
	Boards[Himalayas] = func(_ BoardConfig, r *Reader) Board {
		return &himalayas{r: r, url: "https://himalayas.app/jobs/api"}
	}
}

// himalayas reads https://himalayas.app/jobs/api: the latest remote offers (first page only).
type himalayas struct {
	r   *Reader
	url string
}

func (b *himalayas) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	var res struct {
		Jobs []struct {
			Title          string   `json:"title"`
			Company        string   `json:"companyName"`
			Locations      []string `json:"locationRestrictions"`
			Application    string   `json:"applicationLink"`
			GUID           string   `json:"guid"`
			EmploymentType string   `json:"employmentType"`
			PubDate        int64    `json:"pubDate"`
			Description    string   `json:"description"`
		} `json:"jobs"`
	}
	if err := b.r.getJSON(ctx, b.url, &res); err != nil {
		return BoardResult{}, err
	}
	out := make([]Posting, 0, len(res.Jobs))
	for _, j := range res.Jobs {
		link := j.Application
		if link == "" {
			link = j.GUID
		}
		out = append(out, Posting{Title: j.Title, Company: j.Company, Location: strings.Join(j.Locations, ", "), URL: link,
			Text: Text(j.Description), PostedAt: unixMillis(j.PubDate * 1000), Remote: true, Contract: j.EmploymentType,
			Source: "Himalayas"})
	}
	return BoardResult{Postings: out, Next: cursor}, nil
}
