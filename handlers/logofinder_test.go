package handlers

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/services"

	"github.com/stretchr/testify/assert"
)

type mockLogoFinder struct {
	services.LogoFinderService
	company string
	limit   int
}

func (m *mockLogoFinder) Find(_ context.Context, company string) (*api.LogoItem, *models.ApiError) {
	m.company = company
	if company == "Nobody" {
		return nil, &models.ApiError{Code: http.StatusNotFound, Error: errors.New("logo not found")}
	}
	return &api.LogoItem{Company: company, Key: "acme", Version: 7}, nil
}

func (m *mockLogoFinder) StartFill(limit int) (*api.LogoFillStarted, *models.ApiError) {
	m.limit = limit
	if limit > 50 {
		return nil, &models.ApiError{Code: http.StatusBadRequest, Error: errors.New("limit must be between 1 and 50")}
	}
	return &api.LogoFillStarted{Started: limit != 7}, nil
}

func TestFindLogoHandler(t *testing.T) {
	m := &mockLogoFinder{}
	w := do(asAdmin(FindLogo(m)), http.MethodPost, "/admin/logos/find", "/admin/logos/find", `{"company":"Acme"}`)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "Acme", m.company)
	assert.Contains(t, w.Body.String(), `"key":"acme"`)

	w = do(FindLogo(m), http.MethodPost, "/admin/logos/find", "/admin/logos/find", `{"company":"Nobody"}`)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.Contains(t, w.Body.String(), `"error"`)
	for _, b := range []string{``, `{}`, `{"company":3}`} {
		assert.Equal(t, http.StatusBadRequest, do(FindLogo(m), http.MethodPost, "/admin/logos/find", "/admin/logos/find", b).Code, b)
	}
}

func TestFillLogosHandler(t *testing.T) {
	m := &mockLogoFinder{}
	w := do(FillLogos(m), http.MethodPost, "/internal/logos/fill", "/internal/logos/fill", `{"limit":5}`)
	assert.Equal(t, http.StatusAccepted, w.Code)
	assert.Equal(t, 5, m.limit)
	assert.JSONEq(t, `{"started":true}`, w.Body.String())
	w = do(FillLogos(m), http.MethodPost, "/internal/logos/fill", "/internal/logos/fill", `{"limit":7}`)
	assert.Equal(t, http.StatusAccepted, w.Code)
	assert.JSONEq(t, `{"started":false}`, w.Body.String(), "a batch is already running")

	w = do(FillLogos(m), http.MethodPost, "/internal/logos/fill", "/internal/logos/fill", ``)
	assert.Equal(t, http.StatusAccepted, w.Code, "the body may be empty")
	assert.Equal(t, 0, m.limit)

	assert.Equal(t, http.StatusBadRequest, do(FillLogos(m), http.MethodPost, "/internal/logos/fill", "/internal/logos/fill", `{"limit":"x"}`).Code)
	assert.Equal(t, http.StatusBadRequest, do(FillLogos(m), http.MethodPost, "/internal/logos/fill", "/internal/logos/fill", `{"limit":99}`).Code)
}
