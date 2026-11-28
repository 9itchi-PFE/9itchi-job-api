// Package statistics is the HTTP client for the admin credit tracker of 9itchi-statistics-api: it reports the calls a
// keyed job board consumed. Base URL comes from env, never hard-coded.
package statistics

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// New returns a client; an empty baseURL makes it a no-op.
func New(baseURL, apiKey string) *Client {
	return &Client{BaseURL: baseURL, APIKey: apiKey, HTTP: &http.Client{Timeout: 3 * time.Second}}
}

// Enabled tells whether the tracker is reachable by configuration.
func (c *Client) Enabled() bool { return c != nil && c.BaseURL != "" }

// Report adds a consumption to the provider's monthly total. It never blocks the caller nor fails it.
func (c *Client) Report(provider string, amount int64) {
	if !c.Enabled() || amount <= 0 {
		return
	}
	go c.send(provider, amount)
}

func (c *Client) send(provider string, amount int64) {
	body, _ := json.Marshal(map[string]int64{"amount": amount})
	endpoint := fmt.Sprintf("%s/internal/integrations/%s/usage", c.BaseURL, url.PathEscape(provider))
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", c.APIKey)
	if resp, err := c.HTTP.Do(req); err == nil {
		resp.Body.Close()
	}
}
