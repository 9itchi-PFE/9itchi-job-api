package feeds

import "context"

func init() {
	Boards[Remotive] = func(_ BoardConfig, r *Reader) Board {
		return &remotive{r: r, url: "https://remotive.com/api/remote-jobs"}
	}
}

// remotive reads https://remotive.com/api/remote-jobs (all offers, delayed 24 h). Its terms ask to name Remotive as the
// source, link back to the offer and read at most 4 times a day.
type remotive struct {
	r   *Reader
	url string
}

func (b *remotive) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	var res struct {
		Jobs []struct {
			Title       string `json:"title"`
			Company     string `json:"company_name"`
			Location    string `json:"candidate_required_location"`
			URL         string `json:"url"`
			JobType     string `json:"job_type"`
			Published   string `json:"publication_date"`
			Description string `json:"description"`
		} `json:"jobs"`
	}
	if err := b.r.getJSON(ctx, b.url, &res); err != nil {
		return BoardResult{}, err
	}
	out := make([]Posting, 0, len(res.Jobs))
	for _, j := range res.Jobs {
		out = append(out, Posting{Title: j.Title, Company: j.Company, Location: j.Location, URL: j.URL,
			Text: Text(j.Description), PostedAt: parseTime(j.Published), Remote: true, Contract: j.JobType, Source: "Remotive"})
	}
	return BoardResult{Postings: out, Next: cursor}, nil
}
