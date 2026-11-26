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
