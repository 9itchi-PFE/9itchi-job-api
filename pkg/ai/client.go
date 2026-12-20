// Package ai is the HTTP client for 9itchi-ai-api. Base URL comes from env, never hard-coded.
package ai

import (
	"net/http"
	"time"
)

type Client struct {
	BaseURL string
	APIKey  string
	// HTTP has no timeout of its own: each call is bounded by attemptTimeout (or the book timeout) in post.
	HTTP *http.Client
	// Backoff is the pause before retry number attempt (default 2 s, 4 s); Grace how long a call already sent goes on
	// after its caller's context ends (default inflightGrace). Zero values are the defaults; tests set them.
	Backoff func(attempt int) time.Duration
	Grace   time.Duration
}

func New(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL: baseURL,
		APIKey:  apiKey,
		HTTP:    &http.Client{},
	}
}
