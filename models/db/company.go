package db

import "time"

// CompanySearch is what POST /internal/companies/search looks for in the published offers still open on OpenOn.
// Terms and LocationWords are folded (lower case, no accents); no LocationWords = any place.
type CompanySearch struct {
	Terms         []string
	LocationWords []string
	OpenOn        time.Time
	Limit         int
}

// CompanyOffers is one company's matching offers: its newest one's fields, then the offers' titles, recruiter
// addresses and links, newest first.
type CompanyOffers struct {
	Company     string   `db:"company"`
	CompanyKey  string   `db:"company_key"`
	Description string   `db:"description"`
	Location    string   `db:"location"`
	Titles      []string `db:"titles"`
	ApplyEmails []string `db:"apply_emails"`
	URLs        []string `db:"urls"`
}
