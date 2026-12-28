package bingx

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Client is a BingX REST API client with HMAC SHA256 signing.
type Client struct {
	apiKey     string
	secretKey  string
	baseURLs   []string
	client     *http.Client
	recvWindow int
}

// Response is the standard BingX API response wrapper.
type Response struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

func NewClient(apiKey, secretKey string, baseURLs []string, timeoutSec, recvWindow int) *Client {
	return &Client{
		apiKey:     apiKey,
		secretKey:  secretKey,
		baseURLs:   baseURLs,
		recvWindow: recvWindow,
		client: &http.Client{
			Timeout: time.Duration(timeoutSec) * time.Second,
		},
	}
}

// sign builds the HMAC SHA256 signature for the given parameter string.
func (c *Client) sign(paramStr string) string {
	mac := hmac.New(sha256.New, []byte(c.secretKey))
	mac.Write([]byte(paramStr))
	return hex.EncodeToString(mac.Sum(nil))
}

// buildParamString sorts params by key (ASCII) and joins as key=value&...
func buildParamString(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%s", k, params[k]))
	}
	return strings.Join(parts, "&")
}

// Request makes a signed request to BingX API with domain fallback.
func (c *Client) Request(method, path string, params map[string]string) (*Response, error) {
	if params == nil {
		params = make(map[string]string)
	}
	params["timestamp"] = fmt.Sprintf("%d", time.Now().UnixMilli())
	if c.recvWindow > 0 {
		params["recvWindow"] = fmt.Sprintf("%d", c.recvWindow)
	}

	paramStr := buildParamString(params)
	sig := c.sign(paramStr)
	signed := paramStr + "&signature=" + sig

	var lastErr error
	for _, baseURL := range c.baseURLs {
		resp, err := c.doRequest(method, baseURL+path, signed)
		if err != nil {
			lastErr = err
			// Only fallback on network errors
			if isNetworkError(err) {
				continue
			}
			return nil, err
		}
		return resp, nil
	}
	return nil, fmt.Errorf("all base URLs failed, last error: %w", lastErr)
}

func (c *Client) doRequest(method, url, signed string) (*Response, error) {
	var req *http.Request
	var err error

	switch method {
	case http.MethodGet, http.MethodDelete:
		req, err = http.NewRequest(method, url+"?"+signed, nil)
	case http.MethodPost:
		req, err = http.NewRequest(method, url, strings.NewReader(signed))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	default:
		return nil, fmt.Errorf("unsupported method: %s", method)
	}
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("X-BX-APIKEY", c.apiKey)
	req.Header.Set("X-SOURCE-KEY", "BX-AI-SKILL")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}

	var apiResp Response
	if err := json.Unmarshal(body, &apiResp); err != nil {
		return nil, fmt.Errorf("parse response: %w (body: %s)", err, string(body[:min(len(body), 200)]))
	}

	if apiResp.Code != 0 {
		return &apiResp, fmt.Errorf("BingX error %d: %s", apiResp.Code, apiResp.Msg)
	}

	return &apiResp, nil
}

func isNetworkError(err error) bool {
	// Timeouts and connection errors
	if strings.Contains(err.Error(), "timeout") ||
		strings.Contains(err.Error(), "connection refused") ||
		strings.Contains(err.Error(), "no such host") ||
		strings.Contains(err.Error(), "TLS handshake") {
		return true
	}
	return false
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
