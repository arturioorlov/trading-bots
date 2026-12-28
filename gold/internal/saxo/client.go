package saxo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"time"

	"xauusd-bot/internal/config"
	"xauusd-bot/internal/db"
	"xauusd-bot/internal/logger"
)

type Client struct {
	cfg    config.SaxoConfig
	db     *db.DB
	log    *logger.Logger
	http   *http.Client

	refreshFails    int
	nextRefreshAt   time.Time
}

type TokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	TokenType    string `json:"token_type"`
}

type Quote struct {
	Bid float64
	Ask float64
	Mid float64
}

type OrderRequest struct {
	AccountKey    string         `json:"AccountKey"`
	UIC           int            `json:"Uic"`
	AssetType     string         `json:"AssetType"`
	BuySell       string         `json:"BuySell"`
	Amount        float64        `json:"Amount"`
	OrderType     string         `json:"OrderType"`
	OrderDuration OrderDuration  `json:"OrderDuration"`
	ManualOrder   bool           `json:"ManualOrder"`
	OrderPrice    float64        `json:"OrderPrice,omitempty"`
	ExternalRef   string         `json:"ExternalReference,omitempty"`
}

type OrderDuration struct {
	DurationType string `json:"DurationType"`
}

type OrderResponse struct {
	OrderID string `json:"OrderId"`
}

func NewClient(cfg config.SaxoConfig, database *db.DB, log *logger.Logger) *Client {
	return &Client{
		cfg:  cfg,
		db:   database,
		log:  log,
		http: &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *Client) getToken(ctx context.Context) (string, error) {
	token, _, expiresAt, err := c.db.GetToken(ctx)
	if err != nil {
		return "", fmt.Errorf("no token in DB: %w", err)
	}
	if time.Until(expiresAt) < 0 {
		return "", fmt.Errorf("token expired at %v (waiting for cron refresh)", expiresAt.Format("15:04:05"))
	}
	return token, nil
}

var lastKnownToken string

func (c *Client) handleAuthError(ctx context.Context) {
	newToken, _, _, err := c.db.GetToken(ctx)
	if err == nil && newToken != lastKnownToken {
		lastKnownToken = newToken
		c.log.Info("🔑 token refreshed from DB after 401")
	}
}

func (c *Client) RefreshToken(ctx context.Context, refreshToken string) (string, error) {
	data := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {c.cfg.ClientID},
		"client_secret": {c.cfg.ClientSecret},
	}
	resp, err := c.http.PostForm(c.cfg.TokenURL, data)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("token refresh failed (%d)", resp.StatusCode)
	}
	var tok TokenResponse
	if err := json.Unmarshal(body, &tok); err != nil {
		return "", err
	}
	expiresAt := time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	if err := c.db.SaveToken(ctx, tok.AccessToken, tok.RefreshToken, expiresAt); err != nil {
		c.log.Error("save token: %v", err)
	}
	c.log.Info("token refreshed, expires in %ds", tok.ExpiresIn)
	return tok.AccessToken, nil
}

func (c *Client) doRequest(ctx context.Context, method, path string, body interface{}) ([]byte, error) {
	return c.doRequestWithRetry(ctx, method, path, body, true)
}

func (c *Client) doRequestWithRetry(ctx context.Context, method, path string, body interface{}, canRetry bool) ([]byte, error) {
	token, err := c.getToken(ctx)
	if err != nil {
		return nil, err
	}
	fullURL := c.cfg.BaseURL + path
	var reqBody io.Reader
	var bodyBytes []byte
	if body != nil {
		bodyBytes, _ = json.Marshal(body)
		reqBody = bytes.NewReader(bodyBytes)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, reqBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)

	if resp.StatusCode == 401 && canRetry {
		c.handleAuthError(ctx)
		time.Sleep(2 * time.Second)
		return c.doRequestWithRetry(ctx, method, path, body, false)
	}

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("API error (%d): %s", resp.StatusCode, respBody)
	}
	return respBody, nil
}

func (c *Client) GetQuote(ctx context.Context) (*Quote, error) {
	path := fmt.Sprintf("/trade/v1/infoprices?AssetType=%s&Uic=%d&FieldGroups=PriceInfo,Quote",
		c.cfg.AssetType, c.cfg.UIC)
	body, err := c.doRequest(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Quote struct {
			Bid float64 `json:"Bid"`
			Ask float64 `json:"Ask"`
			Mid float64 `json:"Mid"`
		} `json:"Quote"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	return &Quote{Bid: result.Quote.Bid, Ask: result.Quote.Ask, Mid: result.Quote.Mid}, nil
}

func (c *Client) GetBalance(ctx context.Context) (float64, error) {
	path := fmt.Sprintf("/port/v1/balances?ClientKey=%s&FieldGroups=", c.cfg.AccountKey)
	body, err := c.doRequest(ctx, "GET", path, nil)
	if err != nil {
		return 0, err
	}
	var result struct {
		TotalValue float64 `json:"TotalValue"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return 0, err
	}
	return result.TotalValue, nil
}

func (c *Client) PlaceOrder(ctx context.Context, order OrderRequest) (string, error) {
	body, err := c.doRequest(ctx, "POST", "/trade/v2/orders", order)
	if err != nil {
		return "", err
	}
	var resp OrderResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", err
	}
	return resp.OrderID, nil
}

func (c *Client) CancelOrder(ctx context.Context, orderID string) error {
	path := fmt.Sprintf("/trade/v2/orders/%s?AccountKey=%s", orderID, c.cfg.AccountKey)
	_, err := c.doRequest(ctx, "DELETE", path, nil)
	return err
}

func (c *Client) GetPositions(ctx context.Context) ([]byte, error) {
	path := fmt.Sprintf("/port/v1/positions?ClientKey=%s", c.cfg.AccountKey)
	return c.doRequest(ctx, "GET", path, nil)
}

func (c *Client) GetOpenOrders(ctx context.Context) ([]byte, error) {
	path := fmt.Sprintf("/port/v1/orders?ClientKey=%s", c.cfg.AccountKey)
	return c.doRequest(ctx, "GET", path, nil)
}

type WorkingStop struct {
	OrderID   string
	Price     float64
	Amount    float64
	BuySell   string
	OrderTime time.Time
}

func (c *Client) GetWorkingStops(ctx context.Context, uic int) ([]WorkingStop, error) {
	body, err := c.GetOpenOrders(ctx)
	if err != nil {
		return nil, err
	}
	var result struct {
		Data []struct {
			OrderID       string  `json:"OrderId"`
			UIC           int     `json:"Uic"`
			OpenOrderType string  `json:"OpenOrderType"`
			Price         float64 `json:"Price"`
			Amount        float64 `json:"Amount"`
			BuySell       string  `json:"BuySell"`
			Status        string  `json:"Status"`
			OrderTime     string  `json:"OrderTime"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	var out []WorkingStop
	for _, o := range result.Data {
		if o.UIC != uic {
			continue
		}
		if o.OpenOrderType != "Stop" && o.OpenOrderType != "StopIfTraded" {
			continue
		}
		if o.Status != "" && o.Status != "Working" {
			continue
		}
		t, _ := time.Parse(time.RFC3339, o.OrderTime)
		out = append(out, WorkingStop{
			OrderID:   o.OrderID,
			Price:     o.Price,
			Amount:    o.Amount,
			BuySell:   o.BuySell,
			OrderTime: t,
		})
	}
	return out, nil
}

type Position struct {
	PositionID   string
	UIC          int
	Amount       float64
	BuySell      string
	OpenPrice    float64
	PnL          float64
	ExternalRef  string
	SourceOrderID string
}

func (c *Client) GetParsedPositions(ctx context.Context) ([]Position, error) {
	body, err := c.GetPositions(ctx)
	if err != nil {
		return nil, err
	}
	var result struct {
		Data []struct {
			PositionID   string `json:"PositionId"`
			PositionBase struct {
				UIC               int     `json:"Uic"`
				Amount            float64 `json:"Amount"`
				BuySell           string  `json:"BuySell"`
				OpenPrice         float64 `json:"OpenPrice"`
				ExternalReference string  `json:"ExternalReference"`
				SourceOrderID     string  `json:"SourceOrderId"`
			} `json:"PositionBase"`
			PositionView struct {
				CurrentPrice          float64 `json:"CurrentPrice"`
				AverageOpenPrice      float64 `json:"AverageOpenPrice,omitempty"`
				ProfitLossOnTrade     float64 `json:"ProfitLossOnTrade"`
			} `json:"PositionView"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	var positions []Position
	for _, p := range result.Data {
		buySell := p.PositionBase.BuySell
		amount := p.PositionBase.Amount
		if buySell == "" {
			if amount < 0 {
				buySell = "Sell"
				amount = -amount
			} else {
				buySell = "Buy"
			}
		}
		openPrice := p.PositionBase.OpenPrice
		if openPrice == 0 {
			openPrice = p.PositionView.AverageOpenPrice
		}
		positions = append(positions, Position{
			PositionID:    p.PositionID,
			UIC:           p.PositionBase.UIC,
			Amount:        amount,
			BuySell:       buySell,
			OpenPrice:     openPrice,
			PnL:           p.PositionView.ProfitLossOnTrade,
			ExternalRef:   p.PositionBase.ExternalReference,
			SourceOrderID: p.PositionBase.SourceOrderID,
		})
	}
	return positions, nil
}

func (c *Client) ClosePosition(ctx context.Context, positionID string, buySell string, amount float64) error {
	closeSide := "Sell"
	if buySell == "Sell" {
		closeSide = "Buy"
	}
	type closeRequest struct {
		AccountKey    string        `json:"AccountKey"`
		UIC           int           `json:"Uic"`
		AssetType     string        `json:"AssetType"`
		BuySell       string        `json:"BuySell"`
		Amount        float64       `json:"Amount"`
		OrderType     string        `json:"OrderType"`
		OrderDuration OrderDuration `json:"OrderDuration"`
		PositionID    string        `json:"PositionId"`
	}
	req := closeRequest{
		AccountKey: c.cfg.AccountKey,
		UIC:        c.cfg.UIC,
		AssetType:  c.cfg.AssetType,
		BuySell:    closeSide,
		Amount:     amount,
		OrderType:  "Market",
		OrderDuration: OrderDuration{DurationType: "DayOrder"},
		PositionID: positionID,
	}
	_, err := c.doRequest(ctx, "POST", "/trade/v2/orders", req)
	return err
}

func (c *Client) DeleteAllOrders(ctx context.Context) error {
	body, err := c.GetOpenOrders(ctx)
	if err != nil {
		return err
	}
	var result struct {
		Data []struct {
			OrderID string `json:"OrderId"`
			UIC     int    `json:"Uic"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return err
	}
	for _, o := range result.Data {
		if o.UIC == c.cfg.UIC {
			if err := c.CancelOrder(ctx, o.OrderID); err != nil {
				c.log.Error("delete order %s: %v", o.OrderID, err)
			}
		}
	}
	return nil
}

func (c *Client) DeleteOrdersForPosition(ctx context.Context, positionID string) error {
	body, err := c.GetOpenOrders(ctx)
	if err != nil {
		return err
	}
	var result struct {
		Data []struct {
			OrderID            string `json:"OrderId"`
			UIC                int    `json:"Uic"`
			RelatedPositionID  string `json:"RelatedPositionId"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return err
	}
	for _, o := range result.Data {
		if o.RelatedPositionID == positionID {
			if err := c.CancelOrder(ctx, o.OrderID); err != nil {
				c.log.Error("delete order %s for position %s: %v", o.OrderID, positionID, err)
			}
		}
	}
	return nil
}

func (c *Client) PlaceSLTP(ctx context.Context, buySell string, amount float64, orderType string, price float64, positionID string) (string, error) {
	_ = positionID
	type slTpRequest struct {
		AccountKey    string        `json:"AccountKey"`
		UIC           int           `json:"Uic"`
		AssetType     string        `json:"AssetType"`
		BuySell       string        `json:"BuySell"`
		Amount        float64       `json:"Amount"`
		OrderType     string        `json:"OrderType"`
		OrderDuration OrderDuration `json:"OrderDuration"`
		OrderPrice    float64       `json:"OrderPrice"`
		ManualOrder   bool          `json:"ManualOrder"`
	}

	closeSide := "Sell"
	if buySell == "Sell" {
		closeSide = "Buy"
	}

	req := slTpRequest{
		AccountKey:    c.cfg.AccountKey,
		UIC:           c.cfg.UIC,
		AssetType:     c.cfg.AssetType,
		BuySell:       closeSide,
		Amount:        amount,
		OrderType:     orderType,
		OrderPrice:    RoundToTick(price),
		OrderDuration: OrderDuration{DurationType: "GoodTillCancel"},
		ManualOrder:   false,
	}

	body, err := c.doRequest(ctx, "POST", "/trade/v2/orders", req)
	if err != nil {
		return "", err
	}
	var resp OrderResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", err
	}
	return resp.OrderID, nil
}

func (c *Client) PlaceStopOrder(ctx context.Context, buySell string, amount float64, price float64) (string, error) {
	closeSide := "Sell"
	if buySell == "Sell" {
		closeSide = "Buy"
	}
	order := OrderRequest{
		AccountKey: c.cfg.AccountKey,
		UIC:        c.cfg.UIC,
		AssetType:  c.cfg.AssetType,
		BuySell:    closeSide,
		Amount:     amount,
		OrderType:  "Stop",
		OrderPrice: RoundToTick(price),
		OrderDuration: OrderDuration{DurationType: "GoodTillCancel"},
		ExternalRef: fmt.Sprintf("sl-%s-%.0f", buySell, amount),
	}
	body, err := c.doRequest(ctx, "POST", "/trade/v2/orders", order)
	if err != nil {
		return "", err
	}
	var resp OrderResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return "", err
	}
	return resp.OrderID, nil
}

func RoundToTick(price float64) float64 {
	return math.Round(price*100) / 100
}

func (c *Client) GetAccountKey() string { return c.cfg.AccountKey }
func (c *Client) GetUIC() int           { return c.cfg.UIC }
func (c *Client) GetAssetType() string  { return c.cfg.AssetType }

func (c *Client) IsTokenHealthy() bool {
	return c.refreshFails == 0 || (!c.nextRefreshAt.IsZero() && time.Now().After(c.nextRefreshAt))
}

type HistoricalCandle struct {
	Time  time.Time
	Open  float64
	High  float64
	Low   float64
	Close float64
}

func (c *Client) GetHistoricalCandles(ctx context.Context, horizon int, count int) ([]HistoricalCandle, error) {
	path := fmt.Sprintf("/chart/v1/charts?AssetType=%s&Uic=%d&Horizon=%d&Count=%d&Mode=UpTo",
		c.cfg.AssetType, c.cfg.UIC, horizon, count)
	body, err := c.doRequest(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Data []struct {
			Time       string  `json:"Time"`
			OpenBid    float64 `json:"OpenBid"`
			HighBid    float64 `json:"HighBid"`
			LowBid     float64 `json:"LowBid"`
			CloseBid   float64 `json:"CloseBid"`
			OpenAsk    float64 `json:"OpenAsk"`
			HighAsk    float64 `json:"HighAsk"`
			LowAsk     float64 `json:"LowAsk"`
			CloseAsk   float64 `json:"CloseAsk"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse candles: %w", err)
	}
	var candles []HistoricalCandle
	for _, d := range result.Data {
		t, err := time.Parse("2006-01-02T15:04:05.000000Z", d.Time)
		if err != nil {
			t, _ = time.Parse("2006-01-02T15:04:05Z", d.Time)
		}
		mid := func(bid, ask float64) float64 { return (bid + ask) / 2 }
		candles = append(candles, HistoricalCandle{
			Time:  t,
			Open:  mid(d.OpenBid, d.OpenAsk),
			High:  mid(d.HighBid, d.HighAsk),
			Low:   mid(d.LowBid, d.LowAsk),
			Close: mid(d.CloseBid, d.CloseAsk),
		})
	}
	return candles, nil
}

type ClosedPosition struct {
	OpeningPositionId  string
	ClosingPositionId  string
	BuyOrSell          string
	Amount             float64
	OpenPrice          float64
	ClosingPrice       float64
	ClosedProfitLoss   float64
	CostOpening        float64
	CostClosing        float64
	ExecutionTimeOpen  time.Time
	ExecutionTimeClose time.Time
}

func (cp *ClosedPosition) RealPnL() float64 {
	return cp.ClosedProfitLoss + cp.CostOpening + cp.CostClosing
}

func (c *Client) GetClosedPositions(ctx context.Context, top int) ([]ClosedPosition, error) {
	if top <= 0 || top > 200 {
		top = 200
	}
	path := fmt.Sprintf("/port/v1/closedpositions/?ClientKey=%s&$top=%d", url.QueryEscape(c.cfg.AccountKey), top)
	body, err := c.doRequest(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Data []struct {
			ClosedPosition struct {
				OpeningPositionId  string  `json:"OpeningPositionId"`
				ClosingPositionId  string  `json:"ClosingPositionId"`
				BuyOrSell          string  `json:"BuyOrSell"`
				Amount             float64 `json:"Amount"`
				OpenPrice          float64 `json:"OpenPrice"`
				ClosingPrice       float64 `json:"ClosingPrice"`
				ClosedProfitLoss   float64 `json:"ClosedProfitLoss"`
				CostOpening        float64 `json:"CostOpening"`
				CostClosing        float64 `json:"CostClosing"`
				ExecutionTimeOpen  string  `json:"ExecutionTimeOpen"`
				ExecutionTimeClose string  `json:"ExecutionTimeClose"`
			} `json:"ClosedPosition"`
		} `json:"Data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse closed positions: %w", err)
	}
	out := make([]ClosedPosition, 0, len(result.Data))
	for _, r := range result.Data {
		cp := r.ClosedPosition
		var to, tc time.Time
		if cp.ExecutionTimeOpen != "" {
			to, _ = time.Parse(time.RFC3339Nano, cp.ExecutionTimeOpen)
		}
		if cp.ExecutionTimeClose != "" {
			tc, _ = time.Parse(time.RFC3339Nano, cp.ExecutionTimeClose)
		}
		out = append(out, ClosedPosition{
			OpeningPositionId:  cp.OpeningPositionId,
			ClosingPositionId:  cp.ClosingPositionId,
			BuyOrSell:          cp.BuyOrSell,
			Amount:             cp.Amount,
			OpenPrice:          cp.OpenPrice,
			ClosingPrice:       cp.ClosingPrice,
			ClosedProfitLoss:   cp.ClosedProfitLoss,
			CostOpening:        cp.CostOpening,
			CostClosing:        cp.CostClosing,
			ExecutionTimeOpen:  to,
			ExecutionTimeClose: tc,
		})
	}
	return out, nil
}

func FindClosedPnLByOpeningId(positions []ClosedPosition, openingId string) (float64, int) {
	var total float64
	var n int
	for i := range positions {
		if positions[i].OpeningPositionId == openingId {
			total += positions[i].RealPnL()
			n++
		}
	}
	return total, n
}
