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
