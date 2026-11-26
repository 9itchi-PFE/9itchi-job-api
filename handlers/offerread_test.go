package handlers

import (
	"context"
	"net/http"
	"testing"

	"9itchi-job-api/models"
	"9itchi-job-api/models/api"

	"github.com/stretchr/testify/assert"
)

type mockOfferRead struct{ req api.ReadOfferRequest }

func (m *mockOfferRead) Read(_ context.Context, r api.ReadOfferRequest) (*api.ReadOfferResponse, *models.ApiError) {
	m.req = r
	return &api.ReadOfferResponse{Source: "vermeg.example", Title: "Stage PFE"}, nil
}

func TestReadOfferHandler(t *testing.T) {
	m := &mockOfferRead{}
	w := do(ReadOffer(m), http.MethodPost, "/internal/offers/read", "/internal/offers/read", `{"url":"https://vermeg.example/jobs/1","text":"Stage"}`)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"title":"Stage PFE"`)
	assert.Equal(t, "Stage", m.req.Text)
	for _, b := range []string{`{}`, `{"url":"not a link"}`} {
		assert.Equal(t, http.StatusBadRequest, do(ReadOffer(m), http.MethodPost, "/internal/offers/read", "/internal/offers/read", b).Code, b)
	}
}
