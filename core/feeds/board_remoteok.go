package feeds

import (
	"context"
	"strings"
)

func init() {
	Boards[RemoteOK] = func(_ BoardConfig, r *Reader) Board { return &remoteOK{r: r, url: "https://remoteok.com/api"} }
}

// remoteOK reads https://remoteok.com/api: a legal notice first, then the latest remote offers (one page, no cursor).
// Its terms ask to name Remote OK as the source and to link back to the offer: Source and URL keep both.
type remoteOK struct {
	r   *Reader
	url string
}

func (b *remoteOK) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	var rows []struct {
		Position    string   `json:"position"`
		Company     string   `json:"company"`
		Location    string   `json:"location"`
		URL         string   `json:"url"`
		Date        string   `json:"date"`
		Tags        []string `json:"tags"`
		Description string   `json:"description"`
	}
	if err := b.r.getJSON(ctx, b.url, &rows); err != nil {
		return BoardResult{}, err
	}
	out := []Posting{}
	for _, j := range rows {
		if j.Position == "" || j.URL == "" {
			continue // the legal notice
		}
		out = append(out, Posting{Title: j.Position, Company: j.Company, Location: j.Location, URL: j.URL,
			Text: Text(j.Description), PostedAt: parseTime(j.Date), Remote: true, Contract: strings.Join(j.Tags, ", "),
			Source: "Remote OK"})
	}
	return BoardResult{Postings: out, Next: cursor}, nil
}
