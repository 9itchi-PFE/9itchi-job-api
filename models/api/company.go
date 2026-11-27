package api

// CompanySearchRequest is POST /internal/companies/search (email-api, Recruiter Radar): the words a student looks for,
// the country of the offers ("" = any) and how many companies to return.
type CompanySearchRequest struct {
	Terms   []string `json:"terms" binding:"required,min=1,max=30,dive,max=40"`
	Country string   `json:"country" binding:"omitempty,len=2,alpha"`
	Limit   int      `json:"limit" binding:"required,min=1,max=50"`
}

// CompanySearchResponse lists the companies whose published, still open offers match the terms, best first.
type CompanySearchResponse struct {
	Items []CompanyMatch `json:"items"`
}

// CompanyMatch is one company: Domain is its own web domain ("" when unknown; never a mail provider or a job board),
// Description the newest matching offer's text (<= 2000 characters), Titles up to 5 offer titles, MatchedTerms the
// terms found in its offers. The recruiter address of the offers is never returned.
type CompanyMatch struct {
	Company      string   `json:"company"`
	CompanyKey   string   `json:"company_key"`
	Domain       string   `json:"domain"`
	Description  string   `json:"description"`
	City         string   `json:"city"`
	Country      string   `json:"country"`
	Titles       []string `json:"titles"`
	MatchedTerms []string `json:"matched_terms"`
}
