package services

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/models/mapping"
)

// publicOffersPage is how many offers a public list page shows; publicTopCompanies and publicTopSkills how many
// companies and skills a list names as the most present.
const (
	publicOffersPage   = 20
	publicTopCompanies = 8
	publicTopSkills    = 12
)

// Slug turns a city or company name into the part of an address that names it: accents folded, lower case, words
// joined by dashes (« Société Générale » -> societe-generale). Empty when nothing is left.
func Slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFD.String(strings.ToLower(name)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
		default:
			dash = true
		}
	}
	return b.String()
}

// facet counts offers per slug, keeping the spelling seen most often as the name shown.
type facet struct {
	count    map[string]int
	books    map[string]int
	spelling map[string]map[string]int
	latest   map[string]time.Time
}

func newFacet() *facet {
	return &facet{count: map[string]int{}, books: map[string]int{}, spelling: map[string]map[string]int{}, latest: map[string]time.Time{}}
}

func (f *facet) add(name string) string { return f.addFrom(name, false) }

// addFrom counts one offer under name, and as a PFE book topic when fromBook.
func (f *facet) addFrom(name string, fromBook bool) string {
	slug := Slug(name)
	if slug == "" {
		return ""
	}
	f.count[slug]++
	if fromBook {
		f.books[slug]++
	}
	if f.spelling[slug] == nil {
		f.spelling[slug] = map[string]int{}
	}
	f.spelling[slug][name]++
	return slug
}

// touch keeps the newest publication of the offers under slug.
func (f *facet) touch(slug string, at time.Time) {
	if slug != "" && at.After(f.latest[slug]) {
		f.latest[slug] = at
	}
}

// latestOf is the newest publication under slug, or nil when none is known.
func (f *facet) latestOf(slug string) *time.Time {
	if t, ok := f.latest[slug]; ok {
		return &t
	}
	return nil
}

func (f *facet) name(slug string) string {
	best, n := "", 0
	for s, c := range f.spelling[slug] {
		if c > n || (c == n && s < best) {
			best, n = s, c
		}
	}
	return best
}

// list is the facet's entries, most offers first, then by name.
func (f *facet) list() []api.PublicFacet {
	out := make([]api.PublicFacet, 0, len(f.count))
	for slug, c := range f.count {
		out = append(out, api.PublicFacet{Slug: slug, Name: f.name(slug), Count: c, Books: f.books[slug], Latest: f.latestOf(slug)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// top is the first n entries of the facet's list.
func (f *facet) top(n int) []api.PublicFacet {
	l := f.list()
	return l[:min(n, len(l))]
}

// PublicOffers is GET /public/offers: the published offers still open, newest first, for the pages search engines
// index (all offers, one city, one company). The cities and companies with their counts come with every page; an
// unknown city or company is a 404, so the client never serves an empty page to index.
func (s *jobService) PublicOffers(ctx context.Context, q api.PublicOffersQuery) (*api.PublicOffersResponse, *models.ApiError) {
	if q.Page < 1 {
		q.Page = 1
	}
	if len(q.City) > 100 || len(q.Company) > 200 {
		return nil, badRequest("invalid filter")
	}
	city, company := Slug(q.City), Slug(q.Company)
	filter := newPublicFilter(q)
	if (q.City != "" && city == "") || (q.Company != "" && company == "") {
		return nil, badRequest("invalid filter")
	}
	rows, err := s.repo.PublicOffers(ctx, s.today(), publicIndexMax)
	if err != nil {
		return nil, internalError("public offers", err)
	}
	cities, companies, countries := newFacet(), newFacet(), newFacet()
	keptCompanies, skills := newFacet(), newFacet()
	books := map[string]bool{}
	kept := make([]*db.JobSummary, 0, len(rows))
	for _, r := range rows {
		name := strings.Join(strings.Fields(r.Company), " ")
		c := cities.add(cityOf(r.Location))
		co := companies.addFrom(name, r.BookID != nil)
		cities.touch(c, r.PostedAt)
		companies.touch(co, r.PostedAt)
		countries.add(countryNameOf(r.Location))
		if r.BookID != nil {
			books[*r.BookID] = true
		}
		if (city == "" || c == city) && (company == "" || co == company) && filter.matches(r) {
			kept = append(kept, r)
			keptCompanies.addFrom(name, r.BookID != nil)
			seen := map[string]bool{}
			for _, sk := range r.Skills {
				sk = strings.Join(strings.Fields(sk), " ")
				if k := Slug(sk); k != "" && !seen[k] {
					seen[k] = true
					skills.add(sk)
				}
			}
		}
	}
	if q.Sort == "closing" {
		sort.SliceStable(kept, func(i, j int) bool {
			a, b := kept[i].ClosesOn, kept[j].ClosesOn
			return a != nil && (b == nil || a.Before(*b))
		})
	}
	out := &api.PublicOffersResponse{Total: len(kept), Page: q.Page, PageSize: publicOffersPage,
		Cities: cities.list(), Companies: companies.list(), Countries: countries.list(), Items: []api.PublicOfferItem{},
		AllTotal: len(rows), Books: len(books), TopCompanies: keptCompanies.top(publicTopCompanies),
		Skills: skills.top(publicTopSkills)}
	if city != "" {
		if cities.count[city] == 0 {
			return nil, notFound("city")
		}
		out.City = &api.PublicFacet{Slug: city, Name: cities.name(city), Count: cities.count[city]}
	}
	if company != "" {
		if companies.count[company] == 0 {
			return nil, notFound("company")
		}
		out.Company = &api.PublicFacet{Slug: company, Name: companies.name(company), Count: companies.count[company],
			Books: companies.books[company]}
		out.Book = mainBook(kept)
	}
	from := (q.Page - 1) * publicOffersPage
	if from >= len(kept) {
		if q.Page > 1 {
			return nil, notFound("page")
		}
		return out, nil
	}
	for _, r := range kept[from:min(from+publicOffersPage, len(kept))] {
		j := mapping.ToJobSummaryResponse(r)
		out.Items = append(out.Items, api.PublicOfferItem{ID: j.ID, Title: j.Title, Company: j.Company, Location: j.Location,
			Snippet: j.Snippet, PostedAt: j.PostedAt, StipendTND: j.StipendTND, DurationMonths: j.DurationMonths,
			WorkMode: j.WorkMode, ClosesOn: j.ClosesOn, Skills: j.Skills, EasyApply: j.EasyApply, City: cityOf(j.Location),
			Country: countryNameOf(j.Location), FromBook: r.BookID != nil})
	}
	return out, nil
}

// publicFilter is the search and filters of a public list.
type publicFilter struct {
	words                []string
	paid, remote, book   bool
	minMonths, maxMonths int
}

func newPublicFilter(q api.PublicOffersQuery) publicFilter {
	f := publicFilter{words: strings.Split(Slug(q.Q), "-"), paid: q.Paid, remote: q.Remote, book: q.Book}
	if f.words[0] == "" {
		f.words = nil
	}
	switch q.Months {
	case "1-3":
		f.minMonths, f.maxMonths = 1, 3
	case "4-6":
		f.minMonths, f.maxMonths = 4, 6
	case "7+":
		f.minMonths, f.maxMonths = 7, 99
	}
	return f
}

// matches says whether an offer passes the filters: every word of the search in its title, company, text or
// skills (from the start of a word, accents and case ignored), paid, remote or hybrid, from a book, its duration in the range.
func (f publicFilter) matches(r *db.JobSummary) bool {
	if f.paid && (r.StipendTND == nil || *r.StipendTND <= 0) {
		return false
	}
	if f.remote && (r.WorkMode == nil || (*r.WorkMode != "remote" && *r.WorkMode != "hybrid")) {
		return false
	}
	if f.book && r.BookID == nil {
		return false
	}
	if f.maxMonths > 0 && (r.DurationMonths == nil || *r.DurationMonths < f.minMonths || *r.DurationMonths > f.maxMonths) {
		return false
	}
	if len(f.words) == 0 {
		return true
	}
	text := "-" + Slug(strings.Join(append([]string{r.Title, r.Company, r.Snippet}, r.Skills...), " ")) + "-"
	for _, w := range f.words {
		if !strings.Contains(text, "-"+w) {
			return false
		}
	}
	return true
}

// mainBook is the PFE book most of the offers come from, with its open topics and their earliest deadline (nil
// when none comes from a book; ties go to the smaller id).
func mainBook(rows []*db.JobSummary) *api.PublicBook {
	count := map[string]int{}
	first := map[string]*time.Time{}
	for _, r := range rows {
		if r.BookID == nil {
			continue
		}
		id := *r.BookID
		count[id]++
		if r.ClosesOn != nil && (first[id] == nil || r.ClosesOn.Before(*first[id])) {
			first[id] = r.ClosesOn
		}
	}
	best := ""
	for id, n := range count {
		if best == "" || n > count[best] || (n == count[best] && id < best) {
			best = id
		}
	}
	if best == "" {
		return nil
	}
	b := &api.PublicBook{ID: best, Topics: count[best]}
	if d := first[best]; d != nil {
		s := d.Format("2006-01-02")
		b.ClosesOn = &s
	}
	return b
}
