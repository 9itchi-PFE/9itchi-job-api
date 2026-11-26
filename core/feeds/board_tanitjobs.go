package feeds

import (
	"bytes"
	"context"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"
)

func init() {
	Boards[Tanitjobs] = func(_ BoardConfig, r *Reader) Board {
		return &tanitjobs{r: r, url: "https://www.tanitjobs.com/jobs/"}
	}
}

// tanitjobs reads the listing page https://www.tanitjobs.com/jobs/ (latest offers in Tunisia), where robots.txt allows
// it: one card per offer (title, company, place, contract, an excerpt, the day posted).
type tanitjobs struct {
	r   *Reader
	url string
}

func (b *tanitjobs) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	doc, err := b.r.listing(ctx, b.url)
	if err != nil {
		return BoardResult{}, err
	}
	out := []Posting{}
	walk(doc, func(card *html.Node) {
		if !hasClass(card, "sj-job-card") {
			return
		}
		title := find(card, func(n *html.Node) bool { return hasClass(n, "sj-card-title") })
		link := find(title, func(n *html.Node) bool { return n.Data == "a" })
		if link == nil {
			return
		}
		company := ""
		if c := find(find(card, func(n *html.Node) bool { return hasClass(n, "sj-card-company") }),
			func(n *html.Node) bool { return n.Data == "a" }); c != nil {
			company = textOf(c)
		}
		var posted *time.Time
		if t, err := time.Parse("02/01/2006", textIn(card, "sj-card-date")); err == nil {
			posted = &t
		}
		out = append(out, Posting{Title: textOf(link), Company: company, Location: textIn(card, "sj-loc"),
			URL: attr(link, "href"), Text: textIn(card, "sj-card-desc"), PostedAt: posted, Contract: textIn(card, "sj-type")})
	})
	return BoardResult{Postings: out, Next: cursor}, nil
}

// listing reads one listing page of a job board where robots.txt allows it.
func (r *Reader) listing(ctx context.Context, raw string) (*html.Node, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, ErrBadURL
	}
	if err := r.allowed(ctx, u); err != nil {
		return nil, err
	}
	body, err := r.get(ctx, raw)
	if err != nil {
		return nil, err
	}
	return html.Parse(bytes.NewReader(body))
}

// hasClass tells whether n is an element with this class.
func hasClass(n *html.Node, class string) bool {
	return n != nil && n.Type == html.ElementNode && slices.Contains(strings.Fields(attr(n, "class")), class)
}

// find returns the first element under n (n included) that matches, or nil.
func find(n *html.Node, match func(*html.Node) bool) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && match(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := find(c, match); found != nil {
			return found
		}
	}
	return nil
}

// textIn is the text of the first element under n with this class, or "".
func textIn(n *html.Node, class string) string {
	if found := find(n, func(e *html.Node) bool { return hasClass(e, class) }); found != nil {
		return textOf(found)
	}
	return ""
}
