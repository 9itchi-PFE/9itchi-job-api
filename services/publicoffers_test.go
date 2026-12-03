package services

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
	"9itchi-job-api/services/mocks"
)

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Sfax":                   "sfax",
		" Société  Générale ":    "societe-generale",
		"Ben Arous / Mégrine":    "ben-arous-megrine",
		"L'Ariana":               "l-ariana",
		"صفاقس":                  "",
		"Atlas-Logiciel S.A.R.L": "atlas-logiciel-s-a-r-l",
	} {
		assert.Equal(t, want, Slug(in), in)
	}
}

func TestCityOf(t *testing.T) {
	for in, want := range map[string]string{
		"Sfax, Tunisie": "Sfax", "SFAX": "Sfax", "  La  Marsa ": "Tunis", "Tunisie": "", "": "",
		"Grand Tunis": "Tunis", "lac 1 ,Tunis": "Tunis", "Lac 2": "Tunis", "Tunis, Tunis, Tunisia": "Tunis",
		"Jardins de l'Aouina, Tunis": "Tunis", "Tunis and Sfax": "Tunis", "Sousse, Sidi Bouzid": "Sousse",
		"Hammam Sousse": "Sousse", "Enfidha": "Sousse", "Sahloul, Sousse, Tunisie": "Sousse",
		"Z.I. Menzel Jemil — 7080 Bizerte — Tunisie": "Bizerte", "Soliman, Dhari, Grombalia": "Nabeul",
		"Menzel Temime, Nabeul, Tunisie": "Nabeul", "Knowledge Place, Monastir, Tunisia": "Monastir",
		"El Ghazela": "Ariana", "Sidi Rzig, Mégrine": "Ben Arous", "Zarzis Smart Centre": "Médenine",
		"La Chebba": "Mahdia", "Gabès": "Gabès", "Le Kef": "Le Kef", "Testour": "Béja",
		"Télétravail": "Télétravail", "Anywhere in the World": "Télétravail", "Remote - Europe Timezone": "Télétravail",
		"Poste à distance": "Télétravail", "Homeoffice": "Télétravail",
		"US Only": "À l'étranger", "Canada Only": "À l'étranger", "United States": "À l'étranger", "Europe": "À l'étranger",
		"Latin America Only": "À l'étranger", "Paris": "À l'étranger", "Lyon (69)": "À l'étranger",
		"Germany,  Ireland,  Spain": "À l'étranger",
		"1":                         "", "ELC 14": "", "Multi-sites": "", "CAFPI Tunisie": "",
	} {
		assert.Equal(t, want, cityOf(in), in)
	}
}

// publicRows is a board of 25 open offers: 22 in Sfax at Atlas Logiciel, 2 in Tunis at Société Exemple, 1 remote (« Télétravail »).
func publicRows() []*db.JobSummary {
	rows := []*db.JobSummary{}
	for i := 0; i < 22; i++ {
		rows = append(rows, &db.JobSummary{ID: fmt.Sprintf("s%02d", i), Title: "Sujet", Company: "Atlas Logiciel", Location: "Sfax, Tunisie"})
	}
	rows = append(rows,
		&db.JobSummary{ID: "t1", Company: "Société Exemple", Location: "Tunis"},
		&db.JobSummary{ID: "t2", Company: "societe  exemple", Location: "tunis, Tunisia"},
		&db.JobSummary{ID: "r1", Company: "Atlas Logiciel", Location: "Télétravail"})
	return rows
}

func publicSvc(rows []*db.JobSummary, err error) *jobService {
	return newSvc(&mocks.JobRepository{PublicOffersFn: func(_ context.Context, _ time.Time, limit int) ([]*db.JobSummary, error) {
		return rows, err
	}})
}

func TestPublicOffers(t *testing.T) {
	s := publicSvc(publicRows(), nil)

	res, apiErr := s.PublicOffers(context.Background(), api.PublicOffersQuery{})
	require.Nil(t, apiErr)
	assert.Equal(t, 25, res.Total)
	assert.Len(t, res.Items, publicOffersPage)
	assert.Equal(t, api.PublicFacet{Slug: "sfax", Name: "Sfax", Count: 22}, res.Cities[0])
	assert.Equal(t, api.PublicFacet{Slug: "tunis", Name: "Tunis", Count: 2}, res.Cities[1], "two spellings, one city")
	require.Len(t, res.Cities, 3)
	assert.Equal(t, api.PublicFacet{Slug: "teletravail", Name: "Télétravail", Count: 1}, res.Cities[2], "remote offers have their own entry")
	assert.Equal(t, api.PublicFacet{Slug: "atlas-logiciel", Name: "Atlas Logiciel", Count: 23}, res.Companies[0])
	assert.Nil(t, res.City)
	assert.NotNil(t, res.Items[0].Skills)

	res, apiErr = s.PublicOffers(context.Background(), api.PublicOffersQuery{Page: 2})
	require.Nil(t, apiErr)
	assert.Len(t, res.Items, 5)

	res, apiErr = s.PublicOffers(context.Background(), api.PublicOffersQuery{City: "tunis"})
	require.Nil(t, apiErr)
	assert.Equal(t, 2, res.Total)
	assert.Equal(t, "tunis", res.City.Slug)
	assert.Len(t, res.Cities, 3, "the facets cover the whole board")

	res, apiErr = s.PublicOffers(context.Background(), api.PublicOffersQuery{Company: "Société Exemple"})
	require.Nil(t, apiErr)
	assert.Equal(t, []string{"t1", "t2"}, []string{res.Items[0].ID, res.Items[1].ID})
	assert.Equal(t, "societe-exemple", res.Company.Slug)
}

func TestPublicOffersEmptyBoard(t *testing.T) {
	res, apiErr := publicSvc(nil, nil).PublicOffers(context.Background(), api.PublicOffersQuery{})
	require.Nil(t, apiErr)
	assert.Equal(t, 0, res.Total)
	assert.NotNil(t, res.Items)
	assert.NotNil(t, res.Cities)
}

func TestPublicOffersErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		q    api.PublicOffersQuery
		err  error
		code int
	}{
		"unknown city":    {api.PublicOffersQuery{City: "bizerte"}, nil, 404},
		"unknown company": {api.PublicOffersQuery{Company: "nobody"}, nil, 404},
		"page past end":   {api.PublicOffersQuery{Page: 3}, nil, 404},
		"no letters":      {api.PublicOffersQuery{City: "---"}, nil, 400},
		"too long":        {api.PublicOffersQuery{Company: string(make([]byte, 201))}, nil, 400},
		"db down":         {api.PublicOffersQuery{}, errors.New("down"), 500},
	} {
		_, apiErr := publicSvc(publicRows(), tc.err).PublicOffers(context.Background(), tc.q)
		require.NotNil(t, apiErr, name)
		assert.Equal(t, tc.code, apiErr.Code, name)
	}
}

func TestCountryNameOf(t *testing.T) {
	for in, want := range map[string]string{
		"Sfax, Tunisie": "Tunisie", "Tunisie": "Tunisie", "CAFPI Tunisie": "Tunisie", "La Marsa": "Tunisie",
		"Paris": "France", "Mérignac": "France", "Lyon (69)": "France", "US Only": "États-Unis",
		"Germany,  Ireland,  Spain": "Allemagne", "Toronto, Canada": "Canada", "Remote - Europe Timezone": "",
		"Télétravail": "", "Europe": "", "": "", "Multi-sites": "",
	} {
		assert.Equal(t, want, countryNameOf(in), in)
	}
}

func TestCountryCodeOf(t *testing.T) {
	for in, want := range map[string]string{
		"Sfax, Tunisie": "TN", "La Marsa": "TN", "Paris": "FR", "Toronto, Canada": "CA", "Dubai": "AE",
		"Télétravail": "", "Europe": "", "": "",
	} {
		assert.Equal(t, want, countryCodeOf(in), in)
	}
	// Every country countryNameOf can name has its code.
	for _, name := range countryNames {
		assert.NotEmpty(t, countryCodes[name], name)
	}
}

func TestPublicOffersPagesData(t *testing.T) {
	book, other := "b-1", "b-2"
	d1, d2 := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	rows := []*db.JobSummary{
		{ID: "1", Company: "SOPAL", Location: "Sfax", BookID: &book, ClosesOn: &d1, Skills: []string{"SolidWorks", "CATIA"}},
		{ID: "2", Company: "SOPAL", Location: "Sfax", BookID: &book, ClosesOn: &d2, Skills: []string{"solidworks", " SolidWorks "}},
		{ID: "3", Company: "SOPAL", Location: "Sfax", BookID: &other},
		{ID: "4", Company: "Atlas Logiciel", Location: "Paris", Skills: []string{"Go"}},
		{ID: "5", Company: "Atlas Logiciel", Location: "Télétravail"},
	}
	s := publicSvc(rows, nil)

	res, apiErr := s.PublicOffers(context.Background(), api.PublicOffersQuery{})
	require.Nil(t, apiErr)
	assert.Equal(t, 5, res.AllTotal)
	assert.Equal(t, 2, res.Books)
	assert.Equal(t, []api.PublicFacet{{Slug: "tunisie", Name: "Tunisie", Count: 3}, {Slug: "france", Name: "France", Count: 1}}, res.Countries)
	assert.Equal(t, api.PublicFacet{Slug: "sopal", Name: "SOPAL", Count: 3, Books: 3}, res.Companies[0])
	assert.Equal(t, api.PublicFacet{Slug: "solidworks", Name: "SolidWorks", Count: 2}, res.Skills[0], "counted once per offer")
	assert.Len(t, res.TopCompanies, 2)
	assert.Nil(t, res.Book, "no book without a company")
	assert.Equal(t, "Tunisie", res.Items[0].Country)
	assert.True(t, res.Items[0].FromBook)
	assert.False(t, res.Items[3].FromBook)

	res, apiErr = s.PublicOffers(context.Background(), api.PublicOffersQuery{Company: "sopal"})
	require.Nil(t, apiErr)
	require.NotNil(t, res.Book)
	assert.Equal(t, "b-1", res.Book.ID)
	assert.Equal(t, 2, res.Book.Topics)
	require.NotNil(t, res.Book.ClosesOn)
	assert.Equal(t, "2026-12-08", *res.Book.ClosesOn, "the earliest deadline")
	assert.Equal(t, 3, res.Company.Books)

	res, apiErr = s.PublicOffers(context.Background(), api.PublicOffersQuery{City: "teletravail"})
	require.Nil(t, apiErr)
	assert.Equal(t, []api.PublicFacet{{Slug: "atlas-logiciel", Name: "Atlas Logiciel", Count: 1}}, res.TopCompanies)
	assert.Empty(t, res.Skills)
	assert.NotNil(t, res.Skills)
}

func TestPublicOffersFilters(t *testing.T) {
	book := "b-1"
	pay, zero, four, eight := 800, 0, 4, 8
	remote, site := "remote", "on_site"
	soon, late := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 8, 0, 0, 0, 0, time.UTC)
	rows := []*db.JobSummary{
		{ID: "a", Title: "Maintenance prédictive", Company: "SOPAL", Location: "Sfax", BookID: &book, StipendTND: &pay, DurationMonths: &four, ClosesOn: &late},
		{ID: "b", Title: "Application web", Company: "Atlas Logiciel", Location: "Tunis", Skills: []string{"Go", "React"}, WorkMode: &remote, StipendTND: &zero, ClosesOn: &soon},
		{ID: "c", Title: "Algorithmes", Company: "Atlas Logiciel", Location: "Tunis", WorkMode: &site, DurationMonths: &eight},
	}
	s := publicSvc(rows, nil)
	ids := func(q api.PublicOffersQuery) []string {
		res, apiErr := s.PublicOffers(context.Background(), q)
		require.Nil(t, apiErr)
		out := []string{}
		for _, it := range res.Items {
			out = append(out, it.ID)
		}
		assert.Len(t, res.Cities, 2, "facets stay those of the whole board")
		return out
	}
	assert.Equal(t, []string{"a"}, ids(api.PublicOffersQuery{Q: "predictive"}), "accents ignored")
	assert.Equal(t, []string{"b"}, ids(api.PublicOffersQuery{Q: "go"}), "a skill, from the start of a word: not « algorithmes »")
	assert.Equal(t, []string{"b", "c"}, ids(api.PublicOffersQuery{Q: "atlas"}))
	assert.Equal(t, []string{"a"}, ids(api.PublicOffersQuery{Paid: true}), "0 DT is not paid")
	assert.Equal(t, []string{"b"}, ids(api.PublicOffersQuery{Remote: true}))
	assert.Equal(t, []string{"a"}, ids(api.PublicOffersQuery{Book: true}))
	assert.Equal(t, []string{"a"}, ids(api.PublicOffersQuery{Months: "4-6"}))
	assert.Equal(t, []string{"c"}, ids(api.PublicOffersQuery{Months: "7+"}))
	assert.Equal(t, []string{"b", "a", "c"}, ids(api.PublicOffersQuery{Sort: "closing"}), "earliest deadline first, none last")
	assert.Empty(t, ids(api.PublicOffersQuery{City: "sfax", Q: "web"}), "no match on page 1 is an empty list, not a 404")
}

func TestPublicFacetsCarryTheNewestOffer(t *testing.T) {
	old, recent := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC), time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	rows := []*db.JobSummary{
		{ID: "a", Company: "Atlas Logiciel", Location: "Sfax", PostedAt: old},
		{ID: "b", Company: "Atlas Logiciel", Location: "Sfax", PostedAt: recent},
		{ID: "c", Company: "Société Exemple", Location: "Tunis"},
	}
	res, apiErr := publicSvc(rows, nil).PublicOffers(context.Background(), api.PublicOffersQuery{})
	require.Nil(t, apiErr)
	require.NotNil(t, res.Cities[0].Latest)
	assert.Equal(t, recent, *res.Cities[0].Latest)
	assert.Equal(t, recent, *res.Companies[0].Latest)
	assert.Nil(t, res.Companies[1].Latest, "no publication date known")
}
