package ai

import (
	"context"
	"errors"
)

// ErrUnavailable means ai-api could not read the offer (no provider, provider error, or unreachable).
var ErrUnavailable = errors.New("ai-api unavailable")

// ExtractRequest is the body of POST /ai/jobs/extract.
type ExtractRequest struct {
	Text     string `json:"text"`
	Title    string `json:"title,omitempty"`
	Company  string `json:"company,omitempty"`
	Location string `json:"location,omitempty"`
	Today    string `json:"today,omitempty"`
}

// Offer is what ai-api read in the offer; empty or nil means the text does not say.
type Offer struct {
	IsPFE          bool     `json:"is_pfe"`
	Title          string   `json:"title"`
	Company        string   `json:"company"`
	Location       string   `json:"location"`
	Description    string   `json:"description"`
	StipendTND     *int     `json:"stipend_tnd"`
	DurationMonths *int     `json:"duration_months"`
	WorkMode       string   `json:"work_mode"`
	StartsOn       string   `json:"starts_on"`
	ClosesOn       string   `json:"closes_on"`
	Skills         []string `json:"skills"`
	Topic          string   `json:"topic"`
	PairOK         bool     `json:"pair_ok"`
	ApplyEmail     string   `json:"apply_email"`
}

// ExtractOffer asks ai-api to read one offer. The offer text is never logged.
func (c *Client) ExtractOffer(ctx context.Context, req ExtractRequest) (*Offer, error) {
	var out Offer
	if err := c.post(ctx, "/ai/jobs/extract", req, &out, attemptTimeout, 1<<20, "offer text"); err != nil {
		return nil, unavailableOnEnd(err)
	}
	return &out, nil
}
