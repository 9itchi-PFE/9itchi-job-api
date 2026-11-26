package feeds

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
)

func init() {
	Boards[Keejob] = func(_ BoardConfig, r *Reader) Board {
		return &keejob{r: r, url: "https://www.keejob.com/offres-emploi/"}
	}
}

// keejob reads the listing page https://www.keejob.com/offres-emploi/ (latest offers in Tunisia), where robots.txt
// allows it: one <article> per offer (title, company, contract, an excerpt, place, day posted in French).
type keejob struct {
	r   *Reader
	url string
}

// keejobOfferRe matches the path of one offer (« /offres-emploi/249412/architecte-chef-de-projet/ »).
var keejobOfferRe = regexp.MustCompile(`^/offres-emploi/\d+/`)

func (b *keejob) Fetch(ctx context.Context, cursor int) (BoardResult, error) {
	doc, err := b.r.listing(ctx, b.url)
	if err != nil {
		return BoardResult{}, err
	}
	base, _ := url.Parse(b.url)
	out := []Posting{}
	walk(doc, func(card *html.Node) {
		if card.Type != html.ElementNode || card.Data != "article" {
			return
		}
		title := find(card, func(n *html.Node) bool { return n.Data == "h2" })
		link := find(title, func(n *html.Node) bool { return n.Data == "a" })
		if link == nil {
			return
		}
		u, err := base.Parse(attr(link, "href"))
		if err != nil || !keejobOfferRe.MatchString(u.Path) {
			return
		}
		u.RawQuery = "" // ?source=search
		company := find(card, func(n *html.Node) bool {
			return n.Data == "a" && strings.HasPrefix(attr(n, "href"), "/offres-emploi/entreprises/") && textOf(n) != ""
		})
		text := ""
		if p := find(card, func(n *html.Node) bool { return n.Data == "p" && hasClass(n, "leading-relaxed") }); p != nil {
			text = textOf(p)
		}
		out = append(out, Posting{Title: textOf(link), Company: textOrEmpty(company), Location: iconText(card, "fa-map-marker-alt"),
			URL: u.String(), Text: text, PostedAt: frenchDate(iconText(card, "fa-clock")), Contract: iconText(card, "fa-briefcase")})
	})
	return BoardResult{Postings: out, Next: cursor}, nil
}

// iconText is the text next to a Font Awesome icon (the text of the icon's parent), or "".
func iconText(card *html.Node, icon string) string {
	i := find(card, func(n *html.Node) bool { return n.Data == "i" && hasClass(n, icon) })
	if i == nil || i.Parent == nil {
		return ""
	}
	return textOf(i.Parent)
}

func textOrEmpty(n *html.Node) string {
	if n == nil {
		return ""
	}
	return textOf(n)
}

var frenchMonths = map[string]time.Month{"janvier": 1, "février": 2, "fevrier": 2, "mars": 3, "avril": 4, "mai": 5,
	"juin": 6, "juillet": 7, "août": 8, "aout": 8, "septembre": 9, "octobre": 10, "novembre": 11, "décembre": 12, "decembre": 12}

// frenchDate reads « 26 novembre 2026 », or returns nil.
func frenchDate(s string) *time.Time {
	f := strings.Fields(strings.ToLower(s))
	if len(f) != 3 {
		return nil
	}
	day, err1 := strconv.Atoi(f[0])
	year, err2 := strconv.Atoi(f[2])
	month, ok := frenchMonths[f[1]]
	if err1 != nil || err2 != nil || !ok {
		return nil
	}
	t := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	return &t
}
