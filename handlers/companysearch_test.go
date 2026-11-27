package handlers

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"

	"github.com/stretchr/testify/assert"
)

type mockCompanySearch struct {
	req   api.CompanySearchRequest
	calls int
}

func (m *mockCompanySearch) Search(_ context.Context, r api.CompanySearchRequest) (*api.CompanySearchResponse, *models.ApiError) {
	m.req, m.calls = r, m.calls+1
	return &api.CompanySearchResponse{Items: []api.CompanyMatch{{Company: "Vermeg", Domain: "vermeg.com"}}}, nil
}

func TestSearchCompaniesHandler(t *testing.T) {
	m := &mockCompanySearch{}
	w := do(SearchCompanies(m), http.MethodPost, "/internal/companies/search", "/internal/companies/search",
		`{"terms":["data","python"],"country":"TN","limit":30}`)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"domain":"vermeg.com"`)
	assert.Equal(t, []string{"data", "python"}, m.req.Terms)
	assert.Equal(t, 30, m.req.Limit)

	assert.Equal(t, http.StatusOK, do(SearchCompanies(m), http.MethodPost, "/s", "/s", `{"terms":["go"],"country":"","limit":1}`).Code)

	many := `"` + strings.Repeat(`t","`, 30) + `t"`
	for _, b := range []string{
		`{}`,
		`{"terms":[],"limit":5}`,
		`{"terms":[` + many + `],"limit":5}`,
		`{"terms":["` + strings.Repeat("a", 41) + `"],"limit":5}`,
		`{"terms":["go"],"country":"TUN","limit":5}`,
		`{"terms":["go"],"country":"T1","limit":5}`,
		`{"terms":["go"]}`,
		`{"terms":["go"],"limit":0}`,
		`{"terms":["go"],"limit":51}`,
		`not json`,
	} {
		before := m.calls
		assert.Equal(t, http.StatusBadRequest, do(SearchCompanies(m), http.MethodPost, "/s", "/s", b).Code, b)
		assert.Equal(t, before, m.calls, b)
	}
}
