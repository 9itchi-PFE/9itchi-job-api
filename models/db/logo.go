package db

import "time"

// CompanyLogo is a company's logo without its image (what lists read).
type CompanyLogo struct {
	CompanyKey string    `db:"company_key"`
	Company    string    `db:"company"`
	UpdatedAt  time.Time `db:"updated_at"`
}

// LogoAttempt is a company whose logo is still to find.
type LogoAttempt struct {
	CompanyKey string `db:"company_key"`
	Company    string `db:"company"`
	Tries      int    `db:"tries"`
}

// LogoHints are where a company's domain may show: the PDF of its latest book, its offers' links and recruiter
// addresses (newest first).
type LogoHints struct {
	BookID string
	Links  []string
	Emails []string
}
