package feeds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

// offerLinkRe spots links to one offer on a careers page (English and French paths).
var offerLinkRe = regexp.MustCompile(`(?i)/(jobs?|offres?|emplois?|careers?/[^/]+|o|postings?|stages?|vacanc(y|ies)|job_posting|opportunit(y|ies)|positions?)/[^/?#]+`)

// ErrNoOffer is returned when an offer page has neither JobPosting data nor text.
var ErrNoOffer = errors.New("no offer found on this page")

// Offer reads the one offer page a student links to: its first schema.org JobPosting, else the page text (with the
// page title when the text lacks it) and no Title, so callers can tell structured data from plain text.
// robots.txt is read again on each call: nothing is kept between two links.
func (r *Reader) Offer(ctx context.Context, rawURL string) (Posting, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return Posting{}, ErrBadURL
	}
	u.Fragment = ""
	one := *r
	one.robots = nil
	if err := one.allowed(ctx, u); err != nil {
		return Posting{}, err
	}
	body, err := one.get(ctx, u.String())
	if err != nil {
		return Posting{}, err
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return Posting{}, err
	}
	if found := jobPostings(doc, u); len(found) > 0 {
		return found[0], nil
	}
	text, title := mainText(doc), pageTitle(doc)
	if !strings.Contains(text, title) {
		text = join(title, text)
	}
	if text == "" {
		return Posting{}, ErrNoOffer
	}
	return Posting{URL: u.String(), Text: text}, nil
}

// page reads a careers page: its schema.org JobPosting data, else the offer pages it links to and their JobPosting data.
func (r *Reader) page(ctx context.Context, careersURL string) ([]Posting, error) {
	base, err := url.Parse(careersURL)
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Host == "" {
		return nil, ErrBadURL
	}
	if err := r.allowed(ctx, base); err != nil {
		return nil, err
	}
	body, err := r.get(ctx, base.String())
	if err != nil {
		return nil, err
	}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if found := jobPostings(doc, base); len(found) > 0 {
		return found, nil
	}
	out := []Posting{}
	for _, link := range offerLinks(doc, base) {
		if len(out) >= r.MaxPages {
			break
		}
		if err := r.wait(ctx); err != nil {
			return out, err
		}
		if r.allowed(ctx, link) != nil {
			continue
		}
		body, err := r.get(ctx, link.String())
		if err != nil {
			continue
		}
		d, err := html.Parse(bytes.NewReader(body))
		if err != nil {
			continue
		}
		if found := jobPostings(d, link); len(found) > 0 {
			out = append(out, found...)
			continue
		}
		// No structured data: the page title and its main text, for the review queue to check.
		if title := pageTitle(d); title != "" {
			out = append(out, Posting{Title: title, URL: link.String(), Text: mainText(d)})
		}
	}
	return out, nil
}

// offerLinks lists the links of the page that look like one offer, on the same site, each once.
func offerLinks(doc *html.Node, base *url.URL) []*url.URL {
	seen := map[string]bool{base.String(): true}
	out := []*url.URL{}
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "a" {
			return
		}
		href := attr(n, "href")
		u, err := base.Parse(href)
		if err != nil || !strings.EqualFold(u.Host, base.Host) || (u.Scheme != "https" && u.Scheme != "http") {
			return
		}
		u.Fragment = ""
		if !offerLinkRe.MatchString(u.Path) || seen[u.String()] {
			return
		}
		seen[u.String()] = true
		out = append(out, u)
	})
	return out
}

// jobPostings reads every schema.org JobPosting in the page's JSON-LD (alone, in a list, in @graph or in an ItemList).
func jobPostings(doc *html.Node, page *url.URL) []Posting {
	out := []Posting{}
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode || n.Data != "script" || !strings.Contains(strings.ToLower(attr(n, "type")), "ld+json") || n.FirstChild == nil {
			return
		}
		var v any
		if json.Unmarshal([]byte(n.FirstChild.Data), &v) != nil {
			return
		}
		collect(v, func(m map[string]any) {
			if p, ok := fromJSONLD(m, page); ok {
				out = append(out, p)
			}
		})
	})
	return out
}

// collect calls fn on every object of a JSON-LD value whose @type is JobPosting.
func collect(v any, fn func(map[string]any)) {
	switch t := v.(type) {
	case []any:
		for _, x := range t {
			collect(x, fn)
		}
	case map[string]any:
		if isType(t["@type"], "JobPosting") {
			fn(t)
			return
		}
		for _, k := range []string{"@graph", "itemListElement", "item", "mainEntity"} {
			if x, ok := t[k]; ok {
				collect(x, fn)
			}
		}
	}
}

func isType(v any, want string) bool {
	switch t := v.(type) {
	case string:
		return t == want
	case []any:
		for _, x := range t {
			if s, _ := x.(string); s == want {
				return true
			}
		}
	}
	return false
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case map[string]any:
		for _, k := range []string{"name", "@value", "value"} {
			if s, ok := t[k].(string); ok {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func fromJSONLD(m map[string]any, page *url.URL) (Posting, bool) {
	p := Posting{Title: str(m["title"]), Company: str(m["hiringOrganization"]), Text: Text(html.UnescapeString(str(m["description"])))}
	if p.Title == "" {
		return p, false
	}
	p.URL = page.String()
	if u := str(m["url"]); u != "" {
		if abs, err := page.Parse(u); err == nil && (abs.Scheme == "https" || abs.Scheme == "http") {
			p.URL = abs.String()
		}
	}
	p.PostedAt = parseTime(str(m["datePosted"]))
	p.Remote = str(m["jobLocationType"]) == "TELECOMMUTE"
	locs := []string{}
	var addLoc func(v any)
	addLoc = func(v any) {
		switch t := v.(type) {
		case []any:
			for _, x := range t {
				addLoc(x)
			}
		case map[string]any:
			if a, ok := t["address"].(map[string]any); ok {
				if l := join(", ", str(a["addressLocality"]), str(a["addressRegion"]), str(a["addressCountry"])); l != "" {
					locs = append(locs, l)
				}
			} else if s := str(t["address"]); s != "" {
				locs = append(locs, s)
			} else if s := str(t); s != "" {
				locs = append(locs, s)
			}
		case string:
			if s := strings.TrimSpace(t); s != "" {
				locs = append(locs, s)
			}
		}
	}
	addLoc(m["jobLocation"])
	p.Location = strings.Join(locs, " / ")
	if until := str(m["validThrough"]); until != "" {
		p.Text = join(p.Text, "Date limite : "+until)
	}
	if et := str(m["employmentType"]); et != "" {
		p.Text = join("Type : "+et, p.Text)
	}
	return p, true
}

func pageTitle(doc *html.Node) string {
	var h1, title string
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		if n.Data == "h1" && h1 == "" {
			h1 = strings.TrimSpace(textOf(n))
		}
		if n.Data == "title" && title == "" {
			title = strings.TrimSpace(textOf(n))
		}
	})
	if h1 != "" {
		return h1
	}
	return title
}

// mainText is the page text without navigation, scripts, header and footer.
func mainText(doc *html.Node) string {
	var main *html.Node
	walk(doc, func(n *html.Node) {
		if main == nil && n.Type == html.ElementNode && (n.Data == "main" || n.Data == "article") {
			main = n
		}
	})
	if main == nil {
		main = doc
	}
	var b strings.Builder
	render(main, &b)
	return tidy(b.String())
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func walk(n *html.Node, fn func(*html.Node)) {
	fn(n)
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		walk(c, fn)
	}
}
