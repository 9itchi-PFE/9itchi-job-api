package feeds

import (
	"context"
	"strings"
)

func init() {
	Boards[Arbeitnow] = func(_ BoardConfig, r *Reader) Board {
		return &arbeitnow{r: r, url: "https://www.arbeitnow.com/api/job-board-api"}
	}
}

// arbeitnow reads https://www.arbeitnow.com/api/job-board-api: the latest offers (mostly Germany, first page only).
type arbeitnow struct {
	r   *Reader
	url string
}

func (b *arbeitnow) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	var res struct {
		Data []struct {
			Title       string   `json:"title"`
			Company     string   `json:"company_name"`
			Location    string   `json:"location"`
			URL         string   `json:"url"`
			JobTypes    []string `json:"job_types"`
			Remote      bool     `json:"remote"`
			CreatedAt   int64    `json:"created_at"`
			Description string   `json:"description"`
		} `json:"data"`
	}
	if err := b.r.getJSON(ctx, b.url, &res); err != nil {
		return BoardResult{}, err
	}
	out := make([]Posting, 0, len(res.Data))
	for _, j := range res.Data {
		out = append(out, Posting{Title: j.Title, Company: j.Company, Location: j.Location, URL: j.URL, Text: Text(j.Description),
			PostedAt: unixMillis(j.CreatedAt * 1000), Remote: j.Remote, Contract: strings.Join(j.JobTypes, ", "),
			Source: "Arbeitnow"})
	}
	return BoardResult{Postings: out, Next: cursor}, nil
}
