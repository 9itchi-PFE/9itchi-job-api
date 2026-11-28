package api

import "time"

// LogoItem is a company that has a logo. Version changes each time the logo does: it goes in the image URL so
// that a new logo is never hidden by a cached old one.
type LogoItem struct {
	Company   string    `json:"company"`
	Key       string    `json:"key"`
	Version   int64     `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

// LogoListResponse is every company that has a logo.
type LogoListResponse struct {
	Items []LogoItem `json:"items"`
}

// LogoFillRequest is the body of POST /internal/logos/fill: how many queued companies to try (1..50, 0 = 20).
type LogoFillRequest struct {
	Limit int `json:"limit"`
}

// LogoFillResponse says how many companies were tried and how many got a logo.
type LogoFillResponse struct {
	Tried int `json:"tried"`
	Found int `json:"found"`
}

// LogoFindRequest is the body of POST /admin/logos/find.
type LogoFindRequest struct {
	Company string `json:"company" binding:"required"`
}
