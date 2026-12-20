package ai

import (
	"context"
	"encoding/base64"
)

// LogoImage is an image sent to ai-api, in base64.
type LogoImage struct {
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

// PNGImage wraps a PNG for ai-api.
func PNGImage(png []byte) LogoImage {
	return LogoImage{MediaType: "image/png", Data: base64.StdEncoding.EncodeToString(png)}
}

// LogoLocateRequest is the body of POST /ai/logos/locate: the first page of a PFE book.
type LogoLocateRequest struct {
	Company string    `json:"company"`
	Image   LogoImage `json:"image"`
}

// LogoBox is where the company's logo is on the page: [x0, y0, x1, y1], 0..1000 of its width and height.
type LogoBox struct {
	Found bool   `json:"found"`
	Box   [4]int `json:"box"`
}

// LogoCheckRequest is the body of POST /ai/logos/check: is this image the logo of this company?
type LogoCheckRequest struct {
	Company string    `json:"company"`
	Domain  string    `json:"domain"`
	Image   LogoImage `json:"image"`
}

// LocateLogo asks ai-api where the company's logo is on a page.
func (c *Client) LocateLogo(ctx context.Context, req LogoLocateRequest) (*LogoBox, error) {
	var out LogoBox
	if err := c.postLogo(ctx, "/ai/logos/locate", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CheckLogo asks ai-api whether an image is the company's logo.
func (c *Client) CheckLogo(ctx context.Context, req LogoCheckRequest) (bool, error) {
	var out struct {
		Match bool `json:"match"`
	}
	if err := c.postLogo(ctx, "/ai/logos/check", req, &out); err != nil {
		return false, err
	}
	return out.Match, nil
}

func (c *Client) postLogo(ctx context.Context, path string, in, out any) error {
	return c.post(ctx, path, in, out, attemptTimeout, 1<<16, "image")
}
