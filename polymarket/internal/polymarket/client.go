package polymarket

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"example.com/trading-bots/polymarket/internal/logger"
)

const (
	GammaAPIBase = "https://gamma-api.polymarket.com"
	CLOBAPIBase  = "https://clob.polymarket.com"
	ChainID      = 137 // Polygon mainnet
)

// Client is the Polymarket REST API client
type Client struct {
	gamma *http.Client
	clob  *http.Client
	auth  *Auth
	log   *logger.Logger
}

// NewClient creates a new Polymarket API client
func NewClient(auth *Auth, log *logger.Logger) *Client {
	transport := &http.Transport{
		MaxIdleConns:        20,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     30 * time.Second,
	}

	return &Client{
		gamma: &http.Client{
			Timeout:   10 * time.Second,
			Transport: transport,
		},
		clob: &http.Client{
			Timeout:   10 * time.Second,
			Transport: transport,
		},
		auth: auth,
		log:  log,
	}
}

// --- Gamma API (public, no auth) ---

// GetMarkets fetches markets from Gamma API with optional filters
func (c *Client) GetMarkets(ctx context.Context, params map[string]string) ([]Market, error) {
	u, _ := url.Parse(GammaAPIBase + "/markets")
	q := u.Query()
	for k, v := range params {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.gamma.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gamma get markets: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("gamma status %d: %s", resp.StatusCode, string(body))
	}

	var markets []Market
	if err := json.NewDecoder(resp.Body).Decode(&markets); err != nil {
		return nil, fmt.Errorf("decode markets: %w", err)
	}

	return markets, nil
}

// GetMarketBySlug fetches a single market by slug
func (c *Client) GetMarketBySlug(ctx context.Context, slug string) (*Market, error) {
	markets, err := c.GetMarkets(ctx, map[string]string{"slug": slug})
	if err != nil {
		return nil, err
	}
	if len(markets) == 0 {
		return nil, fmt.Errorf("market not found: %s", slug)
	}
	return &markets[0], nil
}

// GetMarketByConditionID fetches a market by condition_id
func (c *Client) GetMarketByConditionID(ctx context.Context, conditionID string) (*Market, error) {
	markets, err := c.GetMarkets(ctx, map[string]string{"condition_id": conditionID})
	if err != nil {
		return nil, err
	}
	if len(markets) == 0 {
		return nil, fmt.Errorf("market not found by condition_id: %s", conditionID)
	}
	return &markets[0], nil
}

// GetActiveMarkets fetches all active non-closed markets
func (c *Client) GetActiveMarkets(ctx context.Context, limit int) ([]Market, error) {
	return c.GetMarkets(ctx, map[string]string{
		"active": "true",
		"closed": "false",
		"limit":  strconv.Itoa(limit),
	})
}

// --- CLOB API (authenticated) ---

// GetOrderBook fetches the orderbook for a token
func (c *Client) GetOrderBook(ctx context.Context, tokenID string) (*OrderBook, error) {
	u := fmt.Sprintf("%s/book?token_id=%s", CLOBAPIBase, tokenID)

	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.clob.Do(req)
	if err != nil {
		return nil, fmt.Errorf("clob orderbook: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("clob orderbook status %d: %s", resp.StatusCode, string(body))
	}

	var book OrderBook
	if err := json.NewDecoder(resp.Body).Decode(&book); err != nil {
		return nil, fmt.Errorf("decode orderbook: %w", err)
	}

	return &book, nil
}

// GetFeeRate fetches the fee rate for a token
func (c *Client) GetFeeRate(ctx context.Context, tokenID string) (int, error) {
	u := fmt.Sprintf("%s/fee-rate?token_id=%s", CLOBAPIBase, tokenID)

	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return 0, err
	}

	resp, err := c.clob.Do(req)
	if err != nil {
		return 0, fmt.Errorf("get fee rate: %w", err)
	}
	defer resp.Body.Close()

	var fr FeeRateResponse
	if err := json.NewDecoder(resp.Body).Decode(&fr); err != nil {
		return 0, fmt.Errorf("decode fee rate: %w", err)
	}

	return fr.FeeRateBps, nil
}

// GetMidpoint returns the midpoint price for a token
func (c *Client) GetMidpoint(ctx context.Context, tokenID string) (float64, error) {
	u := fmt.Sprintf("%s/midpoint?token_id=%s", CLOBAPIBase, tokenID)

	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return 0, err
	}

	resp, err := c.clob.Do(req)
	if err != nil {
		return 0, fmt.Errorf("get midpoint: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Mid string `json:"mid"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, err
	}

	return strconv.ParseFloat(result.Mid, 64)
}

// GetPrice returns the last price for a token
func (c *Client) GetPrice(ctx context.Context, tokenID string) (float64, error) {
	u := fmt.Sprintf("%s/price?token_id=%s", CLOBAPIBase, tokenID)

	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return 0, err
	}

	resp, err := c.clob.Do(req)
	if err != nil {
		return 0, fmt.Errorf("get price: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Price string `json:"price"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, err
	}

	return strconv.ParseFloat(result.Price, 64)
}
