// Package logos finds a company's logo: the domains its texts name, and the images its website or the icon services
// publish (cmd/importbooks and services/logofinder.go).
package logos

import (
	"regexp"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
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

// CompanyDomain picks the company's own website among the domains its book names: the one whose name looks like the
// company, else the one named most often. Mail providers, social networks and form tools never count.
func CompanyDomain(text, company string) string {
	counts := map[string]int{}
	add := func(host string) {
		host = strings.ToLower(strings.TrimPrefix(strings.ToLower(host), "www."))
		labels := strings.Split(host, ".")
		if len(labels) < 2 || fileExtTLD[labels[len(labels)-1]] || IsGeneric(host) {
			return
		}
		counts[Registrable(host)]++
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
	tokens := CompanyTokens(company)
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

// IsGeneric is true for a site that is not a company's own (mail, social network, form tool).
func IsGeneric(host string) bool {
	for _, g := range genericDomains {
		if host == g || strings.HasSuffix(host, "."+g) {
			return true
		}
	}
	return false
}

// Registrable keeps the name a company registered: « careers.acme.com.tn » → « acme.com.tn ».
func Registrable(host string) string {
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

// CompanyTokens are the words of a company name, without accents, that can show in its domain.
func CompanyTokens(company string) []string {
	stop := map[string]bool{"group": true, "groupe": true, "tunisie": true, "tunisia": true, "sa": true, "sarl": true,
		"the": true, "and": true, "des": true, "les": true, "solutions": true, "consulting": true, "technologies": true}
	var out []string
	for _, w := range strings.FieldsFunc(Fold(company), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) >= 3 && !stop[w] {
			out = append(out, w)
		}
	}
	return out
}

// Fold is s in lower case without accents.
func Fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
