package services

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"9itchi-job-api/core/feeds"
	"9itchi-job-api/models/api"
	"9itchi-job-api/pkg/ai"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakePages struct {
	posting feeds.Posting
	err     error
	got     []string
}

func (f *fakePages) Offer(_ context.Context, rawURL string) (feeds.Posting, error) {
	f.got = append(f.got, rawURL)
	return f.posting, f.err
}

func newOfferRead(p *fakePages, x *fakeExtractor) *offerReadService {
	return &offerReadService{pages: p, ai: x, now: func() time.Time { return fixedNow }}
}

func TestOfferReadText(t *testing.T) {
	pages := &fakePages{}
	x := &fakeExtractor{offers: map[string]*ai.Offer{"": {Title: "Stage PFE DevOps", Company: "Vermeg", Location: "Tunis", ApplyEmail: "rh@vermeg.example"}}}
	res, apiErr := newOfferRead(pages, x).Read(context.Background(), api.ReadOfferRequest{URL: "https://www.linkedin.com/jobs/view/1", Text: " Stage PFE DevOps chez Vermeg "})
	require.Nil(t, apiErr)
	assert.Empty(t, pages.got, "pasted text: the link is not fetched")
	assert.Equal(t, &api.ReadOfferResponse{Source: "linkedin", Title: "Stage PFE DevOps", Company: "Vermeg", Location: "Tunis",
		Description: "Stage PFE DevOps chez Vermeg", ApplyEmail: "rh@vermeg.example", CompanyDomain: "vermeg.example"}, res)
	require.Len(t, x.calls, 1)
	assert.Equal(t, "Stage PFE DevOps chez Vermeg", x.calls[0].Text)
	assert.Equal(t, fixedNow.UTC().Format("2006-01-02"), x.calls[0].Today)

	x.calls = nil
	_, apiErr = newOfferRead(pages, x).Read(context.Background(), api.ReadOfferRequest{URL: "https://x.example/o/1", Text: strings.Repeat("é", 30000)})
	require.Nil(t, apiErr)
	assert.LessOrEqual(t, len(x.calls[0].Text), maxOfferText)
	assert.True(t, strings.HasSuffix(x.calls[0].Text, "é"), "no character cut in half")
}

func TestOfferReadRefusals(t *testing.T) {
	pages := &fakePages{}
	_, apiErr := newOfferRead(pages, &fakeExtractor{}).Read(context.Background(), api.ReadOfferRequest{URL: "ftp://x.example/1"})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusBadRequest, apiErr.Code)

	_, apiErr = newOfferRead(pages, &fakeExtractor{}).Read(context.Background(), api.ReadOfferRequest{URL: "https://lnkd.in/abc"})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusUnprocessableEntity, apiErr.Code)
	assert.Contains(t, apiErr.Error.Error(), "paste the offer text")
	assert.Empty(t, pages.got, "LinkedIn is never fetched")

	for _, err := range []error{feeds.ErrBlocked, feeds.ErrPrivateAddress, feeds.ErrNoOffer, errors.New("fetch x.example: status 500")} {
		x := &fakeExtractor{}
		_, apiErr = newOfferRead(&fakePages{err: err}, x).Read(context.Background(), api.ReadOfferRequest{URL: "https://x.example/o/1"})
		require.NotNil(t, apiErr, err.Error())
		assert.Equal(t, http.StatusUnprocessableEntity, apiErr.Code, err.Error())
		assert.Equal(t, "this site cannot be read: paste the offer text", apiErr.Error.Error())
		assert.Empty(t, x.calls)
	}
}

func TestOfferReadStructuredSkipsAI(t *testing.T) {
	desc := strings.Repeat("Kubernetes, Go. ", 20)
	pages := &fakePages{posting: feeds.Posting{Title: "Stage PFE Cloud", Company: "Vermeg", Location: "Tunis", Text: desc}}
	x := &fakeExtractor{}
	res, apiErr := newOfferRead(pages, x).Read(context.Background(), api.ReadOfferRequest{URL: "https://careers.vermeg.example/jobs/1"})
	require.Nil(t, apiErr)
	assert.Empty(t, x.calls, "JobPosting data with a real description needs no AI")
	assert.Equal(t, &api.ReadOfferResponse{Source: "careers.vermeg.example", Title: "Stage PFE Cloud", Company: "Vermeg", Location: "Tunis", Description: desc, CompanyDomain: "vermeg.example"}, res)
	assert.Equal(t, []string{"https://careers.vermeg.example/jobs/1"}, pages.got)
}

func TestOfferReadAIFallback(t *testing.T) {
	pages := &fakePages{posting: feeds.Posting{Title: "Stage PFE", Company: "Vermeg", Text: "Court."}}
	x := &fakeExtractor{offers: map[string]*ai.Offer{"Stage PFE": {Title: "Stage PFE Data", Description: "Tableaux de bord."}}}
	res, apiErr := newOfferRead(pages, x).Read(context.Background(), api.ReadOfferRequest{URL: "https://vermeg.example/jobs/1"})
	require.Nil(t, apiErr)
	require.Len(t, x.calls, 1)
	assert.Equal(t, "Stage PFE\n\nCourt.", x.calls[0].Text)
	assert.Equal(t, "Vermeg", x.calls[0].Company)
	assert.Equal(t, "Stage PFE Data", res.Title)
	assert.Equal(t, "Vermeg", res.Company, "the page's company when the AI finds none")
	assert.Equal(t, "Tableaux de bord.", res.Description)
	assert.Equal(t, "vermeg.example", res.CompanyDomain, "the page is the company's own site")

	// A job board or an agency is not the company's site.
	board := &fakePages{posting: feeds.Posting{Title: "Stage PFE", Company: "Vermeg", Location: "Tunis", Text: strings.Repeat("Go et Kubernetes. ", 20)}}
	res, apiErr = newOfferRead(board, &fakeExtractor{}).Read(context.Background(), api.ReadOfferRequest{URL: "https://www.tanitjobs.com/job/1"})
	require.Nil(t, apiErr)
	assert.Empty(t, res.CompanyDomain)
	res, apiErr = newOfferRead(board, &fakeExtractor{}).Read(context.Background(), api.ReadOfferRequest{URL: "https://talents.lecloudfacile.com/o/1"})
	require.Nil(t, apiErr)
	assert.Empty(t, res.CompanyDomain, "an agency's page does not carry the company's name")

	// A plain page: no title, the AI reads its text.
	pages = &fakePages{posting: feeds.Posting{Text: "Rien ici."}}
	_, apiErr = newOfferRead(pages, &fakeExtractor{}).Read(context.Background(), api.ReadOfferRequest{URL: "https://vermeg.example/about"})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusUnprocessableEntity, apiErr.Code)
	assert.Equal(t, "no offer found: paste the offer text", apiErr.Error.Error())
}

func TestOfferReadAIUnavailable(t *testing.T) {
	x := &fakeExtractor{err: ai.ErrUnavailable}
	_, apiErr := newOfferRead(&fakePages{}, x).Read(context.Background(), api.ReadOfferRequest{URL: "https://x.example/o/1", Text: "Stage PFE"})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusServiceUnavailable, apiErr.Code)

	x = &fakeExtractor{err: errors.New("unreadable")}
	_, apiErr = newOfferRead(&fakePages{}, x).Read(context.Background(), api.ReadOfferRequest{URL: "https://x.example/o/1", Text: "Stage PFE"})
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusUnprocessableEntity, apiErr.Code)
}
