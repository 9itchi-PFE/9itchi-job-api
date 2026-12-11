package services

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"9itchi-job-api/models/api"
	"9itchi-job-api/models/db"
)

type fakeCompanyFinder struct {
	got  db.CompanySearch
	rows []*db.CompanyOffers
	err  error
	n    int
}

func (f *fakeCompanyFinder) SearchCompanies(_ context.Context, s db.CompanySearch) ([]*db.CompanyOffers, error) {
	f.got, f.n = s, f.n+1
	return f.rows, f.err
}

func companySvc(f *fakeCompanyFinder) *companySearchService {
	return &companySearchService{repo: f, now: func() time.Time { return time.Date(2026, 3, 1, 23, 30, 0, 0, time.UTC) }}
}

func TestCompanyDomain(t *testing.T) {
	for _, c := range []struct {
		name          string
		emails, links []string
		want          string
	}{
		{"company address", []string{"rh@vermeg.com"}, []string{"https://www.linkedin.com/jobs/1"}, "vermeg.com"},
		{"careers label dropped", []string{"jobs@careers.sofrecom.tn"}, nil, "sofrecom.tn"},
		{"webmail then own link", []string{"recrutement.acme@gmail.com"}, []string{"https://www.acme.tn/offres/pfe"}, "acme.tn"},
		{"webmail country tld", []string{"x@yahoo.fr", "y@topnet.tn"}, []string{"https://careers.acme.com/job/2"}, "acme.com"},
		{"proton", []string{"a@proton.me"}, nil, ""},
		{"ats and board links", nil, []string{"https://jobs.lever.co/acme/1", "https://boards.greenhouse.io/acme", "https://www.tanitjobs.com/job/1",
			"https://apply.workable.com/acme", "https://acme.recruitee.com/o/pfe", "https://landing.jobs/at/acme", "https://www.keejob.com/offres-emploi/1"}, ""},
		{"ats then own site", nil, []string{"https://acme.smartrecruiters.com/x", "https://www.acme.io/careers"}, "acme.io"},
		{"ip and bad links", []string{"a@127.0.0.1", "nobody"}, []string{"ftp://acme.com/x", "https://10.0.0.1/x", "https://localhost/x"}, ""},
		{"nothing", nil, nil, ""},
	} {
		assert.Equal(t, c.want, companyDomain(c.emails, c.links), c.name)
	}
}

func TestCompanyDomainFor(t *testing.T) {
	own := []string{"https://9itchi-pfe.com/offres/abc"}
	for _, c := range []struct {
		name, company string
		emails, links []string
		want          string
	}{
		{"own site is never a company", "Telnet", nil, own, ""},
		{"address wins over the own site", "Telnet", []string{"rh@groupe-telnet.net"}, own, "groupe-telnet.net"},
		{"agency careers site", "KPMG Tunisie", nil, []string{"https://www.lyzy.io/jobs/1"}, ""},
		{"recruiting agency", "Canonical", nil, []string{"https://talents.lecloudfacile.com/x"}, ""},
		{"student job board", "AquaDeep", nil, []string{"https://stage.tn/offre/1"}, ""},
		{"aggregator", "Jobs Pro", nil, []string{"https://outdoorcrafted.com/job"}, ""},
		{"own link carries the name", "Enova Robotics", nil, []string{"https://www.enovarobotics.eu/careers"}, "enovarobotics.eu"},
		{"name with a group word", "OneTech Business Solutions", nil, []string{"https://careers.onetech-group.com/x"}, "onetech-group.com"},
		{"short name", "MSA", nil, []string{"https://msasafety.com/jobs"}, "msasafety.com"},
		{"country second level", "Acme", nil, []string{"https://www.acme.co.uk/jobs"}, "acme.co.uk"},
		{"generic word alone is no match", "Tunisie Solutions", nil, []string{"https://solutions.example.com/x"}, ""},
	} {
		assert.Equal(t, c.want, companyDomainFor(c.company, c.emails, c.links), c.name)
	}
}

func TestNormalizeAndMatchTerms(t *testing.T) {
	terms := normalizeTerms([]string{" Développeur ", "Data Science", "développeur", "Full-Stack", "  ", "C++"})
	assert.Equal(t, []string{"developpeur", "data science", "full stack", "c"}, terms)
	text := "Stage PFE : Développeur full-stack\n\nRejoignez l'équipe DATA, cloud et science."
	assert.Equal(t, []string{"developpeur", "full stack"}, matchedTerms(terms, text))
	assert.Equal(t, []string{"data science"}, matchedTerms([]string{"data science", "cloud native"}, "Data   science; cloud"))
}

func TestCountryOf(t *testing.T) {
	for in, want := range map[string]string{"Sfax, Tunisie": "TN", "Gabès": "TN", "Paris, France": "FR", "Remote": "", "": "", "Ben Arous": "TN"} {
		assert.Equal(t, want, countryOf(in), in)
	}
}

func TestSearchCompanies(t *testing.T) {
	desc := strings.Repeat("é", 2500)
	f := &fakeCompanyFinder{rows: []*db.CompanyOffers{
		{Company: " Vermeg ", CompanyKey: "vermeg", Description: "Développeur Python, données. " + desc, Location: "Tunis, Tunisie",
			Titles:      []string{"Stage PFE Data", "stage pfe data", "PFE Python", "A", "B", "C", "D"},
			ApplyEmails: []string{"rh@vermeg.com"}, URLs: []string{"https://www.linkedin.com/jobs/1"}},
		{Company: "Acme", CompanyKey: "acme", Description: "Python", Location: "Remote",
			Titles: []string{"Dev"}, ApplyEmails: []string{"acme.hr@gmail.com"}, URLs: []string{"https://jobs.lever.co/acme/1"}},
	}}
	res, apiErr := companySvc(f).Search(context.Background(), api.CompanySearchRequest{Terms: []string{"Python", "Données", "python", "Go"}, Limit: 30})
	require.Nil(t, apiErr)
	assert.Equal(t, []string{"python", "donnees", "go"}, f.got.Terms)
	assert.Nil(t, f.got.LocationWords)
	assert.Equal(t, 30, f.got.Limit)
	assert.Equal(t, time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC), f.got.OpenOn, "today in Tunis")
	require.Len(t, res.Items, 2)
	v := res.Items[0]
	assert.Equal(t, "Vermeg", v.Company)
	assert.Equal(t, "vermeg", v.CompanyKey)
	assert.Equal(t, "vermeg.com", v.Domain)
	assert.Equal(t, "Tunis", v.City)
	assert.Equal(t, "TN", v.Country)
	assert.Equal(t, []string{"Stage PFE Data", "PFE Python", "A", "B", "C"}, v.Titles)
	assert.Equal(t, []string{"python", "donnees"}, v.MatchedTerms)
	assert.Equal(t, 2000, len([]rune(v.Description)))
	a := res.Items[1]
	assert.Equal(t, "", a.Domain)
	assert.Equal(t, "", a.Country)

	// The recruiter address never leaves the service.
	raw, err := json.Marshal(res)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "rh@vermeg.com")
	assert.NotContains(t, string(raw), "acme.hr@gmail.com")
	assert.NotContains(t, string(raw), "apply_email")
}

func TestSearchCompaniesCountry(t *testing.T) {
	f := &fakeCompanyFinder{rows: []*db.CompanyOffers{{Company: "Acme", Location: "Remote"}}}
	res, apiErr := companySvc(f).Search(context.Background(), api.CompanySearchRequest{Terms: []string{"go"}, Country: "tn", Limit: 5})
	require.Nil(t, apiErr)
	assert.Contains(t, f.got.LocationWords, "tunis")
	assert.Equal(t, "TN", res.Items[0].Country)

	// A country with no known place: no offers, no query.
	f = &fakeCompanyFinder{}
	res, apiErr = companySvc(f).Search(context.Background(), api.CompanySearchRequest{Terms: []string{"go"}, Country: "JP", Limit: 5})
	require.Nil(t, apiErr)
	assert.Empty(t, res.Items)
	assert.Equal(t, 0, f.n)
}

func TestSearchCompaniesErrors(t *testing.T) {
	f := &fakeCompanyFinder{}
	_, apiErr := companySvc(f).Search(context.Background(), api.CompanySearchRequest{Terms: []string{" ", "--"}, Limit: 5})
	require.NotNil(t, apiErr)
	assert.Equal(t, 400, apiErr.Code)
	_, apiErr = companySvc(f).Search(context.Background(), api.CompanySearchRequest{Terms: []string{"go"}, Limit: 0})
	require.NotNil(t, apiErr)
	assert.Equal(t, 400, apiErr.Code)
	assert.Equal(t, 0, f.n)

	f.err = errors.New("db down")
	_, apiErr = companySvc(f).Search(context.Background(), api.CompanySearchRequest{Terms: []string{"go"}, Limit: 5})
	require.NotNil(t, apiErr)
	assert.Equal(t, 500, apiErr.Code)
}
