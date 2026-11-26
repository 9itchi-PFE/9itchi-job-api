package feeds

import (
	"context"
	"encoding/xml"
	"fmt"
	"strings"
	"time"
)

func init() {
	Boards[WeWorkRemotely] = func(_ BoardConfig, r *Reader) Board {
		return &weWorkRemotely{r: r, url: "https://weworkremotely.com/remote-jobs.rss"}
	}
}

// weWorkRemotely reads the RSS feed https://weworkremotely.com/remote-jobs.rss: the latest remote offers, each titled
// « Company: Position ».
type weWorkRemotely struct {
	r   *Reader
	url string
}

func (b *weWorkRemotely) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	body, err := b.r.get(ctx, b.url)
	if err != nil {
		return BoardResult{}, err
	}
	var feed struct {
		Items []struct {
			Title       string `xml:"title"`
			Region      string `xml:"region"`
			Country     string `xml:"country"`
			Type        string `xml:"type"`
			Description string `xml:"description"`
			PubDate     string `xml:"pubDate"`
			Link        string `xml:"link"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(body, &feed); err != nil {
		return BoardResult{}, fmt.Errorf("read %s: unexpected response", hostOf(b.url))
	}
	out := make([]Posting, 0, len(feed.Items))
	for _, j := range feed.Items {
		company, title, ok := strings.Cut(j.Title, ": ")
		if !ok {
			company, title = "", j.Title
		}
		var posted *time.Time
		if t, err := time.Parse(time.RFC1123Z, strings.TrimSpace(j.PubDate)); err == nil {
			t = t.UTC()
			posted = &t
		}
		out = append(out, Posting{Title: strings.TrimSpace(title), Company: strings.TrimSpace(company),
			Location: join(", ", j.Region, j.Country), URL: strings.TrimSpace(j.Link), Text: Text(j.Description),
			PostedAt: posted, Remote: true, Contract: j.Type, Source: "We Work Remotely"})
	}
	return BoardResult{Postings: out, Next: cursor}, nil
}
