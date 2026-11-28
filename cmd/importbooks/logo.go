package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"9itchi-job-api/core/logos"
)

// maxDownload bounds every page and image fetched.
const maxDownload = 2 << 20

// logoFinder looks for a company's logo on its website (core/logos), or does nothing when the web is off.
type logoFinder struct {
	enabled bool
	finder  *logos.Finder
}

func newLogoFinder(enabled bool) *logoFinder {
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		return nil
	}}
	return &logoFinder{enabled: enabled, finder: logos.New(func(ctx context.Context, u string) ([]byte, string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; 9itchibot/1.0; +https://9itchi-pfe.com)")
		res, err := client.Do(req)
		if err != nil {
			return nil, "", err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, "", fmt.Errorf("HTTP %d", res.StatusCode)
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, maxDownload+1))
		if err != nil {
			return nil, "", err
		}
		if len(body) > maxDownload {
			return nil, "", fmt.Errorf("too large")
		}
		return body, res.Request.URL.String(), nil
	})}
}

// find returns the best logo of the site as a PNG, and where it came from.
func (f *logoFinder) find(domain string) ([]byte, string) {
	if !f.enabled || domain == "" {
		return nil, ""
	}
	c, ok := f.finder.Find(context.Background(), domain, nil)
	if !ok {
		return nil, ""
	}
	if c.Source == logos.SourceSite {
		return c.PNG, "site " + domain
	}
	return c.PNG, "service d'icônes (" + c.Strategy + ")"
}

// guessDomain tries the obvious domains of the company (logos.Finder.GuessDomain).
func (f *logoFinder) guessDomain(company string) string {
	if !f.enabled {
		return ""
	}
	return f.finder.GuessDomain(context.Background(), company)
}
