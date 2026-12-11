package services

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"9itchi-job-api/core/feeds"
	"9itchi-job-api/models"
	"9itchi-job-api/models/api"
	"9itchi-job-api/pkg/ai"
)

// maxOfferText bounds the offer text sent to the AI (bytes).
const maxOfferText = 40000

// minStructured is the description length from which a page's JobPosting data is used as is, without the AI.
const minStructured = 200

// OfferPageReader reads the one offer page a student links to (core/feeds public Reader: public addresses only).
type OfferPageReader interface {
	Offer(ctx context.Context, rawURL string) (feeds.Posting, error)
}

// OfferReadService reads an offer a student links to, for email-api's letter from a link. Nothing is stored.
type OfferReadService interface {
	// POST /internal/offers/read: the offer's fields, from the pasted text or else from the page
	Read(ctx context.Context, req api.ReadOfferRequest) (*api.ReadOfferResponse, *models.ApiError)
}

type offerReadService struct {
	pages OfferPageReader
	ai    OfferExtractor
	now   func() time.Time
}

func NewOfferReadService(pages OfferPageReader, extractor OfferExtractor) OfferReadService {
	return &offerReadService{pages: pages, ai: extractor, now: time.Now}
}

func unprocessable(msg string) *models.ApiError {
	return &models.ApiError{Code: http.StatusUnprocessableEntity, Error: errors.New(msg)}
}

func (s *offerReadService) Read(ctx context.Context, req api.ReadOfferRequest) (*api.ReadOfferResponse, *models.ApiError) {
	u, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, badRequest("url must be an http(s) link")
	}
	res := &api.ReadOfferResponse{Source: linkSource(u)}
	text := strings.TrimSpace(req.Text)
	var hint feeds.Posting
	if text == "" {
		// No LinkedIn scraping: the student pastes the offer instead.
		if res.Source == "linkedin" {
			return nil, unprocessable("this site cannot be read: paste the offer text")
		}
		p, err := s.pages.Offer(ctx, u.String())
		if err != nil {
			return nil, unprocessable("this site cannot be read: paste the offer text")
		}
		if p.Title != "" && len(p.Text) >= minStructured {
			res.Title, res.Company, res.Location, res.Description = p.Title, p.Company, p.Location, p.Text
			res.CompanyDomain = companyDomainFor(res.Company, nil, []string{u.String()})
			return res, nil
		}
		hint, text = p, join2(p.Title, p.Text)
	}
	offer, err := s.ai.ExtractOffer(ctx, ai.ExtractRequest{Text: clipBytes(text, maxOfferText), Title: hint.Title, Company: hint.Company,
		Location: hint.Location, Today: s.now().UTC().Format("2006-01-02")})
	if errors.Is(err, ai.ErrUnavailable) {
		return nil, &models.ApiError{Code: http.StatusServiceUnavailable, Error: errors.New("the AI cannot read this offer right now; try again later")}
	}
	if err != nil || offer == nil || strings.TrimSpace(offer.Title) == "" {
		return nil, unprocessable("no offer found: paste the offer text")
	}
	res.Title = offer.Title
	res.Company = firstOf(offer.Company, hint.Company)
	res.Location = firstOf(offer.Location, hint.Location)
	res.Description = firstOf(offer.Description, text)
	res.ApplyEmail = offer.ApplyEmail
	res.CompanyDomain = companyDomainFor(res.Company, []string{res.ApplyEmail}, []string{u.String()})
	return res, nil
}

// join2 puts a title above a text, when there is one.
func join2(title, text string) string {
	if title == "" {
		return text
	}
	return title + "\n\n" + text
}

// clipBytes cuts s to at most n bytes without splitting a character.
func clipBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") // drops a character cut in half
}
