package services

import (
	"context"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/models/mapping"
)

// publicOffersPage is how many offers a public list page shows.
const publicOffersPage = 20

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

// notCities are location words that name no city: the country, or remote work.
var notCities = map[string]bool{"tunisie": true, "tunisia": true, "tn": true, "remote": true, "teletravail": true, "a-distance": true,
	"hybride": true, "hybrid": true, "full-remote": true}

// cityOf is the city of an offer's location: its first part before a comma (« Sfax, Tunisie » -> Sfax), or "" when
// the location names no city.
func cityOf(location string) string {
	first, _, _ := strings.Cut(location, ",")
	first = strings.Join(strings.Fields(first), " ")
	if notCities[Slug(first)] {
		return ""
	}
	return first
}

// facet counts offers per slug, keeping the spelling seen most often as the name shown.
type facet struct {
	count    map[string]int
	spelling map[string]map[string]int
}

func newFacet() *facet { return &facet{count: map[string]int{}, spelling: map[string]map[string]int{}} }

func (f *facet) add(name string) string {
	slug := Slug(name)
	if slug == "" {
		return ""
	}
	f.count[slug]++
	if f.spelling[slug] == nil {
		f.spelling[slug] = map[string]int{}
	}
	f.spelling[slug][name]++
	return slug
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
		out = append(out, api.PublicFacet{Slug: slug, Name: f.name(slug), Count: c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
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
	if (q.City != "" && city == "") || (q.Company != "" && company == "") {
		return nil, badRequest("invalid filter")
	}
	rows, err := s.repo.PublicOffers(ctx, s.today(), publicIndexMax)
	if err != nil {
		return nil, internalError("public offers", err)
	}
	cities, companies := newFacet(), newFacet()
	kept := make([]*db.JobSummary, 0, len(rows))
	for _, r := range rows {
		c := cities.add(cityOf(r.Location))
		co := companies.add(strings.Join(strings.Fields(r.Company), " "))
		if (city == "" || c == city) && (company == "" || co == company) {
			kept = append(kept, r)
		}
	}
	out := &api.PublicOffersResponse{Total: len(kept), Page: q.Page, PageSize: publicOffersPage,
		Cities: cities.list(), Companies: companies.list(), Items: []api.PublicOfferItem{}}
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
		out.Company = &api.PublicFacet{Slug: company, Name: companies.name(company), Count: companies.count[company]}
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
			WorkMode: j.WorkMode, ClosesOn: j.ClosesOn, Skills: j.Skills, EasyApply: j.EasyApply})
	}
	return out, nil
}
