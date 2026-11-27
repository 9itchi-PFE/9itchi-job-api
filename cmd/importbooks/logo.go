package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/gif" // some sites still serve a GIF icon
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"golang.org/x/net/html"
	"golang.org/x/text/unicode/norm"
)

const (
	// minLogoSide is the smallest icon kept: a 16 or 32 px favicon is too blurred on an offer card.
	minLogoSide = 64
	// maxDownload bounds every page and image fetched.
	maxDownload = 2 << 20
	// savedSide is the longest side of a saved logo (the site keeps 256 px).
	savedSide = 512
)

var (
	urlRe   = regexp.MustCompile(`(?i)\b(?:https?://)?(?:www\.)?((?:[a-z0-9-]+\.)+[a-z]{2,})(?:/[^\s]*)?`)
	emailRe = regexp.MustCompile(`(?i)[a-z0-9._%+-]+@((?:[a-z0-9-]+\.)+[a-z]{2,})`)
	// squeezedRe reads hosts in text whose spaces were all removed: some PDFs space out every letter
	// (« p f e @ w e v i o o . c o m »). Only hosts after @, www. or :// count there, and the ending stops at a
	// known extension, since the next word is glued to it (« wevioo.comou »).
	squeezedRe = regexp.MustCompile(`(?i)(?:@|www\.|://)((?:[a-z0-9-]+\.)+?(?:com|net|org|tn|fr|ma|io|ai|co|de|eu|be|ch|ca|us|uk|it|es|app|dev|tech|biz|info|group)(?:\.(?:tn|ma|fr|uk|dz))?)`)
	spaces     = regexp.MustCompile(`\s+`)
)

// genericDomains are sites a book links to that are not the company's own.
var genericDomains = []string{
	"gmail.com", "yahoo.com", "yahoo.fr", "hotmail.com", "hotmail.fr", "outlook.com", "live.com", "icloud.com", "gmx.com",
	"linkedin.com", "lnkd.in", "bit.ly", "tinyurl.com", "forms.gle", "google.com", "goo.gl", "youtube.com", "youtu.be",
	"facebook.com", "fb.com", "instagram.com", "twitter.com", "x.com", "tiktok.com", "wa.me", "whatsapp.com",
	"tally.so", "typeform.com", "jotform.com", "calendly.com", "office.com", "microsoft.com", "forms.office.com",
	"github.com", "gitlab.com", "notion.site", "notion.so", "canva.com", "figma.com", "adobe.com", "apple.com",
	"thetunisianengineers.com", "pfebooks.com", "pfebook.com", "w3.org", "schema.org", "openai.com", "anthropic.com",
	"vercel.app", "netlify.app", "github.io", "talinty.com", "welcometothejungle.com", "rnu.tn", "esprit.tn",
}

// fileExtTLD are endings that look like domains in PDF text but are file names (« rapport.pdf », « app.js »).
var fileExtTLD = map[string]bool{"pdf": true, "png": true, "jpg": true, "jpeg": true, "js": true, "ts": true, "py": true,
	"net": false, "io": false, "html": true, "php": true, "json": true, "md": true, "txt": true, "doc": true, "docx": true,
	"xls": true, "xlsx": true, "ppt": true, "pptx": true, "csv": true, "svg": true, "zip": true, "exe": true, "java": true,
	"go": true, "rs": true, "cs": true, "sh": true, "yml": true, "yaml": true, "vue": true, "jsx": true, "tsx": true,
	"sql": true, "ai": false, "tn": false, "fr": false, "com": false, "org": false, "ma": false}

// companyDomain picks the company's own website among the domains its book names: the one whose name looks like the
// company, else the one named most often. Mail providers, social networks and form tools never count.
func companyDomain(text, company string) string {
	counts := map[string]int{}
	add := func(host string) {
		host = strings.ToLower(strings.TrimPrefix(strings.ToLower(host), "www."))
		labels := strings.Split(host, ".")
		if len(labels) < 2 || fileExtTLD[labels[len(labels)-1]] || isGeneric(host) {
			return
		}
		counts[registrable(host)]++
	}
	for _, m := range emailRe.FindAllStringSubmatch(text, -1) {
		add(m[1])
	}
	for _, m := range urlRe.FindAllStringSubmatch(text, -1) {
		add(m[1])
	}
	for _, m := range squeezedRe.FindAllStringSubmatch(spaces.ReplaceAllString(text, ""), -1) {
		add(m[1])
	}
	if len(counts) == 0 {
		return ""
	}
	tokens := companyTokens(company)
	type cand struct {
		host  string
		score int
	}
	var cands []cand
	for h, n := range counts {
		s := n
		flat := strings.ReplaceAll(strings.Split(h, ".")[0], "-", "")
		// Each word of the company name found in the domain counts far more than how often the domain shows.
		for _, t := range tokens {
			if strings.Contains(flat, t) {
				s += 100
			}
		}
		if s < 100 && len(flat) >= 4 && strings.Contains(strings.Join(tokens, ""), flat) {
			s += 100
		}
		cands = append(cands, cand{h, s})
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score > cands[j].score
		}
		return cands[i].host < cands[j].host
	})
	return cands[0].host
}

func isGeneric(host string) bool {
	for _, g := range genericDomains {
		if host == g || strings.HasSuffix(host, "."+g) {
			return true
		}
	}
	return false
}

// registrable keeps the name a company registered: « careers.acme.com.tn » → « acme.com.tn ».
func registrable(host string) string {
	l := strings.Split(host, ".")
	n := 2
	if len(l) >= 3 && len(l[len(l)-2]) <= 3 && len(l[len(l)-1]) == 2 { // .com.tn, .co.ma, .org.tn
		n = 3
	}
	if len(l) <= n {
		return host
	}
	return strings.Join(l[len(l)-n:], ".")
}

// companyTokens are the words of a company name, without accents, that can show in its domain.
func companyTokens(company string) []string {
	stop := map[string]bool{"group": true, "groupe": true, "tunisie": true, "tunisia": true, "sa": true, "sarl": true,
		"the": true, "and": true, "des": true, "les": true, "solutions": true, "consulting": true, "technologies": true}
	var out []string
	for _, w := range strings.FieldsFunc(fold(company), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) >= 3 && !stop[w] {
			out = append(out, w)
		}
	}
	return out
}

func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// logoFinder looks for a company's logo on its website.
type logoFinder struct {
	enabled bool
	get     func(url string) ([]byte, string, error) // body, final URL
}

func newLogoFinder(enabled bool) *logoFinder {
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		return nil
	}}
	return &logoFinder{enabled: enabled, get: func(u string) ([]byte, string, error) {
		req, err := http.NewRequest(http.MethodGet, u, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; 9itchibot/1.0; +https://9itchi-pfe.com)")
		res, err := client.Do(req)
		if err != nil {
			return nil, "", err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("HTTP %d", res.StatusCode)
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, maxDownload+1))
		if err != nil {
			return nil, "", err
		}
		if len(body) > maxDownload {
			return nil, "", fmt.Errorf("too large")
		}
		return body, res.Request.URL.String(), nil
	}}
}

// find returns the best logo of the site as a PNG, and where it came from.
func (f *logoFinder) find(domain string) ([]byte, string) {
	if !f.enabled || domain == "" {
		return nil, ""
	}
	var cands []iconCand
	if page, final, err := f.get("https://" + domain + "/"); err == nil {
		cands = iconLinks(page, final)
	} else if page, final, err := f.get("https://www." + domain + "/"); err == nil {
		cands = iconLinks(page, final)
	}
	cands = append(cands,
		iconCand{URL: "https://" + domain + "/apple-touch-icon.png", Rank: 1},
		iconCand{URL: "https://www.google.com/s2/favicons?sz=256&domain=" + url.QueryEscape(domain), Rank: 0, Source: "Google (favicon)"},
	)
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Rank > cands[j].Rank })
	for _, c := range cands {
		data, _, err := f.get(c.URL)
		if err != nil {
			continue
		}
		img := decodeIcon(data)
		if img == nil || img.Bounds().Dx() < minLogoSide || img.Bounds().Dy() < minLogoSide {
			continue
		}
		out, err := encodePNG(img)
		if err != nil {
			continue
		}
		src := c.Source
		if src == "" {
			src = "site " + domain
		}
		return out, src
	}
	return nil, ""
}

// guessDomain tries acme.tn, acme.com.tn and acme.com for « Acme », and keeps the first whose home page names the
// company in its title, so that a homonym's site is not taken.
func (f *logoFinder) guessDomain(company string) string {
	tokens := companyTokens(company)
	if !f.enabled || len(tokens) == 0 {
		return ""
	}
	base := strings.Join(tokens, "")
	for _, d := range []string{base + ".tn", base + ".com.tn", base + ".com"} {
		page, _, err := f.get("https://" + d + "/")
		if err != nil {
			page, _, err = f.get("https://www." + d + "/")
		}
		if err == nil && strings.Contains(strings.ReplaceAll(fold(pageTitle(page)), " ", ""), tokens[0]) {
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
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if title != "" {
			return
		}
		if n.Type == html.ElementNode && n.Data == "title" && n.FirstChild != nil {
			title = n.FirstChild.Data
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return title
}

// iconCand is an icon a page links to; Rank orders them, best first.
type iconCand struct {
	URL    string
	Rank   int
	Source string
}

// iconLinks reads the <link rel="…icon…"> of a page: the apple-touch-icon first (180 px, plain background), then the
// largest declared size. SVG icons are skipped: the site accepts only PNG, JPEG and WebP.
func iconLinks(page []byte, base string) []iconCand {
	doc, err := html.Parse(bytes.NewReader(page))
	if err != nil {
		return nil
	}
	baseURL, _ := url.Parse(base)
	var out []iconCand
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "link" {
			var rel, href, sizes, typ string
			for _, a := range n.Attr {
				switch strings.ToLower(a.Key) {
				case "rel":
					rel = strings.ToLower(a.Val)
				case "href":
					href = a.Val
				case "sizes":
					sizes = strings.ToLower(a.Val)
				case "type":
					typ = strings.ToLower(a.Val)
				}
			}
			if strings.Contains(rel, "icon") && href != "" && !strings.Contains(rel, "mask") && !strings.Contains(typ, "svg") &&
				!strings.HasSuffix(strings.ToLower(strings.Split(href, "?")[0]), ".svg") {
				if u, err := baseURL.Parse(href); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
					rank := 10 + sideOf(sizes)
					if strings.Contains(rel, "apple-touch-icon") {
						rank = 1000 + sideOf(sizes)
					}
					out = append(out, iconCand{URL: u.String(), Rank: rank})
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return out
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

// decodeIcon reads a PNG, JPEG, GIF or WebP, or the largest PNG inside an ICO file.
func decodeIcon(data []byte) image.Image {
	if len(data) > 6 && binary.LittleEndian.Uint16(data[0:2]) == 0 && binary.LittleEndian.Uint16(data[2:4]) == 1 {
		return decodeICO(data)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width*cfg.Height > 16_000_000 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	return img
}

func decodeICO(data []byte) image.Image {
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	var best image.Image
	for i := 0; i < count && 6+16*(i+1) <= len(data); i++ {
		e := data[6+16*i : 6+16*(i+1)]
		size := int(binary.LittleEndian.Uint32(e[8:12]))
		off := int(binary.LittleEndian.Uint32(e[12:16]))
		if off < 0 || size <= 0 || off+size > len(data) {
			continue
		}
		chunk := data[off : off+size]
		if !bytes.HasPrefix(chunk, []byte("\x89PNG")) {
			continue // a BMP entry: too old and too small to be worth it
		}
		if img, err := png.Decode(bytes.NewReader(chunk)); err == nil && (best == nil || img.Bounds().Dx() > best.Bounds().Dx()) {
			best = img
		}
	}
	return best
}

func encodePNG(img image.Image) ([]byte, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w > savedSide || h > savedSide {
		if w >= h {
			w, h = savedSide, max(1, h*savedSide/b.Dx())
		} else {
			w, h = max(1, w*savedSide/b.Dy()), savedSide
		}
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
