package services

import (
	"context"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"

	"golang.org/x/text/unicode/norm"
)

// companyDescription bounds the offer text returned per company (characters); companyTitles the titles.
const (
	companyDescription = 2000
	companyTitles      = 5
)

// CompanyOfferFinder groups the open offers matching some terms by company (repositories.JobRepository).
type CompanyOfferFinder interface {
	SearchCompanies(ctx context.Context, s db.CompanySearch) ([]*db.CompanyOffers, error)
}

// CompanySearchService finds the companies of the platform's offers for email-api's Recruiter Radar.
type CompanySearchService interface {
	// POST /internal/companies/search: companies whose published, still open offers match the terms, best first
	Search(ctx context.Context, req api.CompanySearchRequest) (*api.CompanySearchResponse, *models.ApiError)
}

type companySearchService struct {
	repo CompanyOfferFinder
	now  func() time.Time
}

func NewCompanySearchService(repo CompanyOfferFinder) CompanySearchService {
	return &companySearchService{repo: repo, now: time.Now}
}

// countryWords are the folded location words that place an offer in a country; a country not listed has no offers.
var countryWords = map[string][]string{
	"TN": {"tunis", "sfax", "sousse", "ariana", "ben arous", "nabeul", "monastir", "bizerte", "gabes", "kairouan", "mahdia",
		"manouba", "hammamet", "la marsa", "charguia", "megrine", "ghazala", "djerba", "medenine", "gafsa", "jendouba",
		"kasserine", "sidi bouzid", "zaghouan", "siliana", "tozeur", "kebili", "tataouine", "le kef"},
	"FR": {"france", "paris", "lyon", "marseille", "toulouse", "lille", "nantes", "bordeaux", "strasbourg", "montpellier",
		"rennes", "sophia antipolis"},
	"MA": {"maroc", "morocco", "casablanca", "rabat", "marrakech", "tanger"},
	"DZ": {"algerie", "algeria", "alger"},
	"DE": {"germany", "deutschland", "allemagne", "berlin", "munich", "munchen", "hamburg", "frankfurt"},
	"BE": {"belgique", "belgium", "bruxelles", "brussels"},
	"CH": {"suisse", "switzerland", "geneve", "zurich", "lausanne"},
	"CA": {"canada", "montreal", "toronto", "quebec"},
}

// countryOrder is the order countryOf tries the countries in (Tunisia first: most offers are there).
var countryOrder = []string{"TN", "FR", "MA", "DZ", "DE", "BE", "CH", "CA"}

// freeMailHosts are webmail providers: an address there says nothing about the company's domain.
var freeMailHosts = labelSet("gmail", "googlemail", "yahoo", "ymail", "hotmail", "outlook", "live", "msn", "aol", "icloud",
	"me", "mac", "gmx", "proton", "protonmail", "pm", "laposte", "orange", "wanadoo", "free", "sfr", "topnet", "planet",
	"gnet", "yandex", "zoho", "tutanota")

// jobBoardHosts are job boards, aggregators and ATS: an offer link there is not the company's site.
var jobBoardHosts = labelSet("linkedin", "lnkd", "indeed", "tanitjobs", "keejob", "welcometothejungle", "wttj", "lever",
	"greenhouse", "workable", "smartrecruiters", "recruitee", "adzuna", "jsearch", "theirstack", "careerjet", "remoteok",
	"remotive", "himalayas", "jobicy", "arbeitnow", "landingjobs", "weworkremotely", "glassdoor", "monster", "jobteaser",
	"hellowork", "optioncarriere", "jooble", "bayt", "emploitunisie", "farojob", "ashbyhq", "teamtailor", "jobvite",
	"myworkdayjobs", "workday", "bamboohr", "breezy", "personio", "taleo", "icims", "successfactors", "join")

// jobBoardSuffixes are job boards whose name is split by a dot.
var jobBoardSuffixes = []string{"landing.jobs", "forms.gle", "docs.google.com", "forms.office.com"}

// careersLabels are first labels of a careers site (careers.acme.com -> acme.com).
var careersLabels = labelSet("careers", "career", "jobs", "job", "emploi", "emplois", "recrutement", "carrieres", "carriere",
	"talent", "talents", "apply", "recruitment", "hr", "rh")

func labelSet(names ...string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, n := range names {
		out[n] = true
	}
	return out
}

// today is the current day in Tunis.
func (s *companySearchService) today() time.Time {
	y, m, d := s.now().In(tunis).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (s *companySearchService) Search(ctx context.Context, req api.CompanySearchRequest) (*api.CompanySearchResponse, *models.ApiError) {
	terms := normalizeTerms(req.Terms)
	if len(terms) == 0 {
		return nil, badRequest("terms must have at least one word")
	}
	if req.Limit < 1 || req.Limit > 50 {
		return nil, badRequest("limit must be between 1 and 50")
	}
	country := strings.ToUpper(strings.TrimSpace(req.Country))
	out := &api.CompanySearchResponse{Items: []api.CompanyMatch{}}
	var words []string
	if country != "" {
		if words = countryWords[country]; words == nil {
			return out, nil
		}
	}
	rows, err := s.repo.SearchCompanies(ctx, db.CompanySearch{Terms: terms, LocationWords: words, OpenOn: s.today(), Limit: req.Limit})
	if err != nil {
		return nil, internalError("company search", err)
	}
	for _, r := range rows {
		titles := uniqueTitles(r.Titles, companyTitles)
		c := api.CompanyMatch{
			Company:      strings.TrimSpace(r.Company),
			CompanyKey:   CompanyKey(r.Company),
			Domain:       companyDomain(r.ApplyEmails, r.URLs),
			Description:  clip(strings.TrimSpace(r.Description), companyDescription),
			City:         cityOf(r.Location),
			Country:      country,
			Titles:       titles,
			MatchedTerms: matchedTerms(terms, strings.Join(r.Titles, " ")+" "+r.Description),
		}
		if c.Country == "" {
			c.Country = countryOf(r.Location)
		}
		out.Items = append(out.Items, c)
	}
	return out, nil
}

// fold is s in lower case without accents (« Développeur » -> développeur -> developpeur).
func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// words is s folded, its letters and digits only, one space between words (« Full-Stack  Dév » -> full stack dev).
func words(s string) string {
	return strings.Join(strings.FieldsFunc(fold(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// normalizeTerms folds the terms and drops empty and repeated ones, keeping their order.
func normalizeTerms(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range in {
		if w := words(t); w != "" && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

// matchedTerms are the terms found as whole words in text.
func matchedTerms(terms []string, text string) []string {
	hay := " " + words(text) + " "
	out := []string{}
	for _, t := range terms {
		if strings.Contains(hay, " "+t+" ") {
			out = append(out, t)
		}
	}
	return out
}

// uniqueTitles keeps the first n distinct titles (case and spaces ignored).
func uniqueTitles(in []string, n int) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.Join(strings.Fields(t), " ")
		if k := strings.ToLower(t); t != "" && !seen[k] {
			seen[k] = true
			out = append(out, t)
			if len(out) == n {
				break
			}
		}
	}
	return out
}

// countryOf is the country code of an offer's location, or "" when it names no known place.
func countryOf(location string) string {
	loc := " " + words(location) + " "
	for _, code := range countryOrder {
		for _, w := range countryWords[code] {
			if strings.Contains(loc, w) {
				return code
			}
		}
	}
	return ""
}

// companyDomain is the company's own domain: the host of a recruiter address that is not a webmail, else the host of
// an offer link that is not a job board or ATS, else "". The addresses themselves are never returned.
func companyDomain(emails, links []string) string {
	for _, e := range emails {
		if i := strings.LastIndex(e, "@"); i >= 0 {
			if h := ownHost(e[i+1:], freeMailHosts); h != "" {
				return h
			}
		}
	}
	for _, l := range links {
		if u, err := url.Parse(strings.TrimSpace(l)); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
			if h := ownHost(u.Hostname(), jobBoardHosts); h != "" {
				return h
			}
		}
	}
	return ""
}

// ownHost is host in lower case without www. or a careers label, or "" when it is an address, has no dot, or one of
// its labels (the top-level one aside) is denied.
func ownHost(host string, deny map[string]bool) string {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "" || net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return ""
	}
	labels := strings.Split(host, ".")
	for _, l := range labels[:len(labels)-1] {
		if l == "" || deny[l] {
			return ""
		}
	}
	for _, s := range jobBoardSuffixes {
		if host == s || strings.HasSuffix(host, "."+s) {
			return ""
		}
	}
	for len(labels) > 2 && (labels[0] == "www" || careersLabels[labels[0]]) {
		labels = labels[1:]
	}
	return strings.Join(labels, ".")
}
