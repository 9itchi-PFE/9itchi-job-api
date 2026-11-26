package db

import "time"

// CompanyLogo is a company's logo without its image (what lists read).
type CompanyLogo struct {
	CompanyKey string    `db:"company_key"`
	Company    string    `db:"company"`
	UpdatedAt  time.Time `db:"updated_at"`
}
