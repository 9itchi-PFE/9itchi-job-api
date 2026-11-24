package feeds

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"strings"
)

// lever reads https://api.lever.co/v0/postings/{board}?mode=json (EU boards: api.eu.lever.co).
func (r *Reader) lever(ctx context.Context, base, board string) ([]Posting, error) {
	if err := checkBoard(board); err != nil {
		return nil, err
	}
	var rows []struct {
		Text       string `json:"text"`
		HostedURL  string `json:"hostedUrl"`
		CreatedAt  int64  `json:"createdAt"`
		Categories struct {
			Location     string   `json:"location"`
			AllLocations []string `json:"allLocations"`
			Commitment   string   `json:"commitment"`
		} `json:"categories"`
		DescriptionPlain string `json:"descriptionPlain"`
		Lists            []struct {
			Text    string `json:"text"`
			Content string `json:"content"`
		} `json:"lists"`
		AdditionalPlain string `json:"additionalPlain"`
		WorkplaceType   string `json:"workplaceType"`
	}
	if err := r.getJSON(ctx, fmt.Sprintf("%s/v0/postings/%s?mode=json", base, url.PathEscape(board)), &rows); err != nil {
		return nil, err
	}
	out := make([]Posting, 0, len(rows))
	for _, j := range rows {
		parts := []string{j.Categories.Commitment, j.DescriptionPlain}
		for _, l := range j.Lists {
			parts = append(parts, l.Text, Text(l.Content))
		}
		parts = append(parts, j.AdditionalPlain)
		loc := j.Categories.Location
		if len(j.Categories.AllLocations) > 1 {
			loc = strings.Join(j.Categories.AllLocations, ", ")
		}
		out = append(out, Posting{Title: j.Text, Location: loc, URL: j.HostedURL, Text: join(parts...),
			PostedAt: unixMillis(j.CreatedAt), Remote: j.WorkplaceType == "remote"})
	}
	return out, nil
}

// greenhouse reads https://boards-api.greenhouse.io/v1/boards/{board}/jobs?content=true (content is escaped HTML).
func (r *Reader) greenhouse(ctx context.Context, board string) ([]Posting, error) {
	if err := checkBoard(board); err != nil {
		return nil, err
	}
	var res struct {
		Jobs []struct {
			Title          string `json:"title"`
			AbsoluteURL    string `json:"absolute_url"`
			UpdatedAt      string `json:"updated_at"`
			FirstPublished string `json:"first_published"`
			Location       struct {
				Name string `json:"name"`
			} `json:"location"`
			Content string `json:"content"`
		} `json:"jobs"`
	}
	if err := r.getJSON(ctx, fmt.Sprintf("%s/v1/boards/%s/jobs?content=true", r.GreenhouseBase, url.PathEscape(board)), &res); err != nil {
		return nil, err
	}
	out := make([]Posting, 0, len(res.Jobs))
	for _, j := range res.Jobs {
		posted := parseTime(j.FirstPublished)
		if posted == nil {
			posted = parseTime(j.UpdatedAt)
		}
		out = append(out, Posting{Title: j.Title, Location: j.Location.Name, URL: j.AbsoluteURL,
			Text: Text(html.UnescapeString(j.Content)), PostedAt: posted})
	}
	return out, nil
}

// recruitee reads https://{board}.recruitee.com/api/offers/.
func (r *Reader) recruitee(ctx context.Context, board string) ([]Posting, error) {
	if err := checkBoard(board); err != nil {
		return nil, err
	}
	var res struct {
		Offers []struct {
			Title        string `json:"title"`
			CareersURL   string `json:"careers_url"`
			Description  string `json:"description"`
			Requirements string `json:"requirements"`
			Location     string `json:"location"`
			City         string `json:"city"`
			Country      string `json:"country"`
			PublishedAt  string `json:"published_at"`
			Remote       bool   `json:"remote"`
			CompanyName  string `json:"company_name"`
		} `json:"offers"`
	}
	if err := r.getJSON(ctx, fmt.Sprintf(r.RecruiteeBase, board)+"/api/offers/", &res); err != nil {
		return nil, err
	}
	out := make([]Posting, 0, len(res.Offers))
	for _, j := range res.Offers {
		loc := j.Location
		if loc == "" {
			loc = join(", ", j.City, j.Country)
		}
		out = append(out, Posting{Title: j.Title, Company: j.CompanyName, Location: loc, URL: j.CareersURL,
			Text: join(Text(j.Description), Text(j.Requirements)), PostedAt: parseTime(j.PublishedAt), Remote: j.Remote})
	}
	return out, nil
}

// workable reads https://apply.workable.com/api/v1/widget/accounts/{board}?details=true.
func (r *Reader) workable(ctx context.Context, board string) ([]Posting, error) {
	if err := checkBoard(board); err != nil {
		return nil, err
	}
	var res struct {
		Name string `json:"name"`
		Jobs []struct {
			Title         string `json:"title"`
			URL           string `json:"url"`
			City          string `json:"city"`
			State         string `json:"state"`
			Country       string `json:"country"`
			Telecommuting bool   `json:"telecommuting"`
			PublishedOn   string `json:"published_on"`
			Description   string `json:"description"`
		} `json:"jobs"`
	}
	if err := r.getJSON(ctx, fmt.Sprintf("%s/api/v1/widget/accounts/%s?details=true", r.WorkableBase, url.PathEscape(board)), &res); err != nil {
		return nil, err
	}
	out := make([]Posting, 0, len(res.Jobs))
	for _, j := range res.Jobs {
		out = append(out, Posting{Title: j.Title, Company: res.Name, Location: join(", ", j.City, j.State, j.Country), URL: j.URL,
			Text: Text(j.Description), PostedAt: parseTime(j.PublishedOn), Remote: j.Telecommuting})
	}
	return out, nil
}

// smartRecruiters reads https://api.smartrecruiters.com/v1/companies/{board}/postings, then the details of the postings kept.
func (r *Reader) smartRecruiters(ctx context.Context, board string, keep func(string) bool) ([]Posting, error) {
	if err := checkBoard(board); err != nil {
		return nil, err
	}
	base := fmt.Sprintf("%s/v1/companies/%s/postings", r.SmartRecruitersBase, url.PathEscape(board))
	var list struct {
		Content []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			ReleasedDate string `json:"releasedDate"`
			Location     struct {
				City    string `json:"city"`
				Country string `json:"country"`
				Remote  bool   `json:"remote"`
			} `json:"location"`
			Company struct {
				Name string `json:"name"`
			} `json:"company"`
		} `json:"content"`
	}
	if err := r.getJSON(ctx, base+"?limit=100", &list); err != nil {
		return nil, err
	}
	out := []Posting{}
	for _, j := range list.Content {
		country := j.Location.Country
		if strings.EqualFold(country, "tn") {
			country = "Tunisia"
		}
		loc := join(", ", j.Location.City, country)
		if !keep(loc) || !boardRe.MatchString(j.ID) {
			continue
		}
		if len(out) >= r.MaxPages {
			break
		}
		var d struct {
			PostingURL string `json:"postingUrl"`
			JobAd      struct {
				Sections struct {
					JobDescription struct {
						Text string `json:"text"`
					} `json:"jobDescription"`
					Qualifications struct {
						Text string `json:"text"`
					} `json:"qualifications"`
					AdditionalInformation struct {
						Text string `json:"text"`
					} `json:"additionalInformation"`
				} `json:"sections"`
			} `json:"jobAd"`
		}
		if err := r.getJSON(ctx, base+"/"+url.PathEscape(j.ID), &d); err != nil {
			return nil, err
		}
		s := d.JobAd.Sections
		out = append(out, Posting{Title: j.Name, Company: j.Company.Name, Location: loc, URL: d.PostingURL,
			Text:     join(Text(s.JobDescription.Text), Text(s.Qualifications.Text), Text(s.AdditionalInformation.Text)),
			PostedAt: parseTime(j.ReleasedDate), Remote: j.Location.Remote})
	}
	return out, nil
}

// join keeps the non-blank parts: with a separator first (join(", ", a, b)) or paragraphs (join(a, b)).
func join(parts ...string) string {
	sep := "\n\n"
	if len(parts) > 0 && parts[0] == ", " {
		sep, parts = ", ", parts[1:]
	}
	kept := []string{}
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, sep)
}
