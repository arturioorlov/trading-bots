package coinalyze

import (
	"net/http"
	"time"
)

// Client is a thin Coinalyze REST API client. Methods are added in topic
// files (oi.go, etc).
type Client struct {
	baseURL string
	apiKey  string
	httpc   *http.Client
}

// New constructs a Client. timeoutSec ≤ 0 falls back to 5 seconds.
func New(baseURL, apiKey string, timeoutSec int) *Client {
	if timeoutSec <= 0 {
		timeoutSec = 5
	}
	return &Client{
		baseURL: baseURL,
		apiKey:  apiKey,
		httpc:   &http.Client{Timeout: time.Duration(timeoutSec) * time.Second},
	}
}
