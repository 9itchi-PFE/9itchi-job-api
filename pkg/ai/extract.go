package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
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
	if c == nil || c.BaseURL == "" {
		return nil, ErrUnavailable
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/ai/jobs/extract", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("x-api-key", c.APIKey)
	resp, err := c.HTTP.Do(hr)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	switch {
	case resp.StatusCode == http.StatusBadRequest:
		return nil, fmt.Errorf("ai-api refused the offer text")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	var out Offer
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("%w: unreadable reply", ErrUnavailable)
	}
	return &out, nil
}
