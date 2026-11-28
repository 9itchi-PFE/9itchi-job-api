package logos

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Where a logo was found: the values of company_logos.source (an admin upload is "admin").
const (
	SourceSite        = "site"
	SourceIconService = "icon_service"
	SourceBookCover   = "book_cover"
)

// defaultMaxFetches bounds the images fetched for one domain.
const defaultMaxFetches = 12

var domainRe = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$`)

// Getter fetches a URL and returns its body and the URL it ended at, after redirects. Fetches of company websites
// go through an SSRF-guarded client (feeds.NewPublicReader) in the service.
type Getter func(ctx context.Context, url string) ([]byte, string, error)

// Candidate is a logo a strategy found, as a PNG of at least MinSide a side.
type Candidate struct {
	PNG []byte
	// Source is SourceSite or SourceIconService; Strategy names the strategy, URL the image read.
	Source, Strategy, URL string
}

// Page is a company's home page, read once for every strategy. Doc is nil when the page could not be read.
type Page struct {
	Domain string
	URL    *url.URL
	Doc    *html.Node
}

// Strategy is one place a logo is looked for: URLs lists the images to try there, best first.
type Strategy struct {
	Name   string
	Source string
	URLs   func(ctx context.Context, get Getter, p *Page) []string
}

// Strategies are tried in this order; a new place to look is one more entry here, callers do not change.
var Strategies = []Strategy{
	{Name: "json-ld", Source: SourceSite, URLs: jsonLDLogos},
	{Name: "icons", Source: SourceSite, URLs: iconURLs},
	{Name: "manifest", Source: SourceSite, URLs: manifestIcons},
	{Name: "header-img", Source: SourceSite, URLs: headerImages},
	{Name: "google", Source: SourceIconService, URLs: func(_ context.Context, _ Getter, p *Page) []string {
		return []string{"https://www.google.com/s2/favicons?domain=" + url.QueryEscape(p.Domain) + "&sz=256"}
	}},
	{Name: "duckduckgo", Source: SourceIconService, URLs: func(_ context.Context, _ Getter, p *Page) []string {
		return []string{"https://icons.duckduckgo.com/ip3/" + p.Domain + ".ico"}
	}},
}

// Finder looks for a company's logo on its website, then on the icon services.
type Finder struct {
	Get        Getter
	Strategies []Strategy
	// MaxFetches bounds the images fetched for one domain (0: 12).
	MaxFetches int
}

// New returns a Finder with the default strategies.
func New(get Getter) *Finder {
	return &Finder{Get: get, Strategies: Strategies}
}

// ValidDomain is true for a bare host name such as « acme.com.tn » (no scheme, port or path).
func ValidDomain(domain string) bool {
	return len(domain) <= 253 && domainRe.MatchString(domain)
}

// Find tries the strategies in order and returns the first image of at least MinSide a side that accept takes
// (nil accept takes any).
func (f *Finder) Find(ctx context.Context, domain string, accept func(Candidate) bool) (Candidate, bool) {
	domain = strings.ToLower(strings.TrimPrefix(strings.ToLower(domain), "www."))
	if f == nil || f.Get == nil || !ValidDomain(domain) {
		return Candidate{}, false
	}
	p := f.home(ctx, domain)
	limit := f.MaxFetches
	if limit <= 0 {
		limit = defaultMaxFetches
	}
	seen := map[string]bool{}
	for _, s := range f.Strategies {
		for _, u := range s.URLs(ctx, f.Get, p) {
			if seen[u] || ctx.Err() != nil {
				continue
			}
			if len(seen) >= limit {
				return Candidate{}, false
			}
			seen[u] = true
			data, _, err := f.Get(ctx, u)
			if err != nil {
				continue
			}
			img := DecodeIcon(data)
			if !Large(img) {
				continue
			}
			out, err := EncodePNG(img)
			if err != nil {
				continue
			}
			c := Candidate{PNG: out, Source: s.Source, Strategy: s.Name, URL: u}
			if accept == nil || accept(c) {
				return c, true
			}
		}
	}
	return Candidate{}, false
}

// home reads https://domain/, else https://www.domain/.
func (f *Finder) home(ctx context.Context, domain string) *Page {
	p := &Page{Domain: domain, URL: &url.URL{Scheme: "https", Host: domain, Path: "/"}}
	for _, u := range []string{"https://" + domain + "/", "https://www." + domain + "/"} {
		body, final, err := f.Get(ctx, u)
		if err != nil {
			continue
		}
		doc, err := html.Parse(bytes.NewReader(body))
		if err != nil {
			continue
		}
		if fu, err := url.Parse(final); err == nil && fu.Host != "" {
			p.URL = fu
		}
		p.Doc = doc
		break
	}
	return p
}

// GuessDomain tries acme.tn, acme.com.tn and acme.com for « Acme », and keeps the first whose home page names the
// company in its title, so that a homonym's site is not taken.
func (f *Finder) GuessDomain(ctx context.Context, company string) string {
	tokens := CompanyTokens(company)
	if f == nil || f.Get == nil || len(tokens) == 0 {
		return ""
	}
	base := strings.Join(tokens, "")
	for _, d := range []string{base + ".tn", base + ".com.tn", base + ".com"} {
		page, _, err := f.Get(ctx, "https://"+d+"/")
		if err != nil {
			page, _, err = f.Get(ctx, "https://www."+d+"/")
		}
		if err == nil && strings.Contains(strings.ReplaceAll(Fold(pageTitle(page)), " ", ""), tokens[0]) {
			return d
		}
	}
	return ""
}

// pageTitle is the <title> of an HTML page.
func pageTitle(page []byte) string {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return ""
	}
	var title string
	walk(doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "title" && n.FirstChild != nil {
			title = n.FirstChild.Data
			return false
		}
		return title == ""
	})
	return title
}

// walk visits n and its descendants in document order while visit returns true.
func walk(n *html.Node, visit func(*html.Node) bool) bool {
	if !visit(n) {
		return false
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if !walk(c, visit) {
			return false
		}
	}
	return true
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

// resolve makes href absolute against base; "" for anything but http(s) and for SVG files.
func resolve(base *url.URL, href string) string {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(strings.ToLower(href), "data:") {
		return ""
	}
	u, err := base.Parse(href)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.HasSuffix(strings.ToLower(u.Path), ".svg") {
		return ""
	}
	return u.String()
}

// iconCand is an icon a page links to; Rank orders them, best first.
type iconCand struct {
	URL  string
	Rank int
}

// iconLinks reads the <link rel="…icon…"> of a page: the apple-touch-icon first (180 px, plain background), then the
// largest declared size. SVG icons are skipped: the site accepts only PNG, JPEG and WebP.
func iconLinks(doc *html.Node, base *url.URL) []iconCand {
	var out []iconCand
	walk(doc, func(n *html.Node) bool {
		if n.Type != html.ElementNode || n.Data != "link" {
			return true
		}
		rel, sizes, typ := strings.ToLower(attr(n, "rel")), strings.ToLower(attr(n, "sizes")), strings.ToLower(attr(n, "type"))
		if !strings.Contains(rel, "icon") || strings.Contains(rel, "mask") || strings.Contains(typ, "svg") {
			return true
		}
		if u := resolve(base, attr(n, "href")); u != "" {
			rank := 10 + sideOf(sizes)
			if strings.Contains(rel, "apple-touch-icon") {
				rank = 1000 + sideOf(sizes)
			}
			out = append(out, iconCand{URL: u, Rank: rank})
		}
		return true
	})
	sort.SliceStable(out, func(i, j int) bool { return out[i].Rank > out[j].Rank })
	return out
}

// iconURLs are the icons the page links to, then /apple-touch-icon.png, which many sites serve unlinked.
func iconURLs(_ context.Context, _ Getter, p *Page) []string {
	var out []string
	if p.Doc != nil {
		for _, c := range iconLinks(p.Doc, p.URL) {
			out = append(out, c.URL)
		}
	}
	return append(out, "https://"+p.Domain+"/apple-touch-icon.png")
}

// sideOf reads « 192x192 » (the largest when several are listed).
func sideOf(sizes string) int {
	best := 0
	for _, s := range strings.Fields(sizes) {
		w, _, _ := strings.Cut(s, "x")
		if n, err := strconv.Atoi(w); err == nil && n > best {
			best = n
		}
	}
	return best
}

// jsonLDLogos reads the "logo" of the schema.org Organization the page describes in JSON-LD: a URL, or an
// ImageObject with a url (or contentUrl).
func jsonLDLogos(_ context.Context, _ Getter, p *Page) []string {
	if p.Doc == nil {
		return nil
	}
	var out []string
	walk(p.Doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "script" && strings.Contains(strings.ToLower(attr(n, "type")), "ld+json") && n.FirstChild != nil {
			var v any
			if json.Unmarshal([]byte(n.FirstChild.Data), &v) == nil {
				for _, l := range orgLogos(v) {
					if u := resolve(p.URL, l); u != "" {
						out = append(out, u)
					}
				}
			}
		}
		return true
	})
	return out
}

// orgLogos collects the logos of every organization in a JSON-LD value (@graph, publisher and arrays included).
func orgLogos(v any) []string {
	var out []string
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			out = append(out, orgLogos(e)...)
		}
	case map[string]any:
		if isOrg(t["@type"]) {
			out = append(out, logoURLs(t["logo"])...)
		}
		for k, e := range t {
			if k != "logo" {
				out = append(out, orgLogos(e)...)
			}
		}
	}
	return out
}

func isOrg(typ any) bool {
	switch t := typ.(type) {
	case string:
		return strings.Contains(t, "Organization") || strings.Contains(t, "Corporation") || strings.Contains(t, "Business")
	case []any:
		for _, e := range t {
			if isOrg(e) {
				return true
			}
		}
	}
	return false
}

func logoURLs(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case map[string]any:
		for _, k := range []string{"url", "contentUrl"} {
			if s, ok := t[k].(string); ok && s != "" {
				return []string{s}
			}
		}
	case []any:
		var out []string
		for _, e := range t {
			out = append(out, logoURLs(e)...)
		}
		return out
	}
	return nil
}

// manifestIcons reads the icons of the web app manifest the page links to, largest first.
func manifestIcons(ctx context.Context, get Getter, p *Page) []string {
	if p.Doc == nil {
		return nil
	}
	var href string
	walk(p.Doc, func(n *html.Node) bool {
		if n.Type == html.ElementNode && n.Data == "link" && strings.EqualFold(strings.TrimSpace(attr(n, "rel")), "manifest") {
			href = attr(n, "href")
			return false
		}
		return true
	})
	murl := resolve(p.URL, href)
	if murl == "" {
		return nil
	}
	body, final, err := get(ctx, murl)
	if err != nil {
		return nil
	}
	return parseManifest(body, final)
}

// parseManifest lists a manifest's icons, largest first, without SVG.
func parseManifest(body []byte, manifestURL string) []string {
	var m struct {
		Icons []struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
			Type  string `json:"type"`
		} `json:"icons"`
	}
	base, err := url.Parse(manifestURL)
	if err != nil || json.Unmarshal(body, &m) != nil {
		return nil
	}
	var cands []iconCand
	for _, i := range m.Icons {
		if strings.Contains(strings.ToLower(i.Type), "svg") {
			continue
		}
		if u := resolve(base, i.Src); u != "" {
			cands = append(cands, iconCand{URL: u, Rank: sideOf(strings.ToLower(i.Sizes))})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Rank > cands[j].Rank })
	out := make([]string, 0, len(cands))
	for _, c := range cands {
		out = append(out, c.URL)
	}
	return out
}

// headerImages are the <img> whose class, id, alt or src says « logo », those inside <header> first. SVG is skipped.
func headerImages(_ context.Context, _ Getter, p *Page) []string {
	if p.Doc == nil {
		return nil
	}
	var inHeader, elsewhere []string
	var visit func(n *html.Node, header bool)
	visit = func(n *html.Node, header bool) {
		if n.Type == html.ElementNode {
			if n.Data == "header" {
				header = true
			}
			if n.Data == "img" {
				src := attr(n, "src")
				if strings.HasPrefix(strings.ToLower(src), "data:") || src == "" {
					src = attr(n, "data-src")
				}
				said := strings.ToLower(attr(n, "class") + " " + attr(n, "id") + " " + attr(n, "alt") + " " + src)
				if strings.Contains(said, "logo") {
					if u := resolve(p.URL, src); u != "" {
						if header {
							inHeader = append(inHeader, u)
						} else {
							elsewhere = append(elsewhere, u)
						}
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c, header)
		}
	}
	visit(p.Doc, false)
	return append(inHeader, elsewhere...)
}
