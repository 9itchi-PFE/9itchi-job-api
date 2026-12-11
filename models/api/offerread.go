package api

// ReadOfferRequest is POST /internal/offers/read (email-api): the link of an offer a student wants to write to,
// and the offer text when the student pasted it (then the link is not fetched).
type ReadOfferRequest struct {
	URL  string `json:"url" binding:"required,url,max=2048"`
	Text string `json:"text" binding:"max=40000"`
}

// ReadOfferResponse is what the offer says. Source is « linkedin » or the site's host. Nothing is stored.
type ReadOfferResponse struct {
	Source      string `json:"source"`
	Title       string `json:"title"`
	Company     string `json:"company"`
	Location    string `json:"location"`
	Description string `json:"description"`
	ApplyEmail  string `json:"apply_email"`
	// CompanyDomain is the company's own site when the offer shows it (its apply address, else its link when that is
	// the company's own site, never a job board or an agency); "" when it does not.
	CompanyDomain string `json:"company_domain"`
}
