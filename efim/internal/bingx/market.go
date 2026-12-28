package bingx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// Ticker is the 24h price change response.
type Ticker struct {
	Symbol         string  `json:"symbol"`
	LastPrice      float64 `json:"lastPrice,string"`
	BidPrice       float64 `json:"bidPrice,string"`
	AskPrice       float64 `json:"askPrice,string"`
	HighPrice      float64 `json:"highPrice,string"`
	LowPrice       float64 `json:"lowPrice,string"`
	Volume         float64 `json:"volume,string"`
	PriceChange    float64 `json:"priceChange,string"`
	PriceChangePct float64 `json:"priceChangePercent,string"`
}

// Kline is a single candlestick.
type Kline struct {
	OpenTime  int64
	Open      float64
	High      float64
	Low       float64
	Close     float64
	Volume    float64
	CloseTime int64
}

// BookTicker is the best bid/ask.
type BookTicker struct {
	Symbol   string  `json:"symbol"`
	BidPrice float64 `json:"bid_price"`
	BidQty   float64 `json:"bid_qty"`
	AskPrice float64 `json:"ask_price"`
	AskQty   float64 `json:"ask_qty"`
}

// bookTickerWrapper wraps the nested response.
type bookTickerWrapper struct {
	BookTicker BookTicker `json:"book_ticker"`
}

// GetTicker returns 24h price change statistics.
func (c *Client) GetTicker(symbol string) (*Ticker, error) {
	params := map[string]string{"symbol": symbol}
	resp, err := c.Request(http.MethodGet, "/openApi/swap/v2/quote/ticker", params)
	if err != nil {
		return nil, err
	}
	// BingX returns single object for ticker when symbol specified
	var t Ticker
	if err := json.Unmarshal(resp.Data, &t); err != nil {
		// Try array
		var tickers []Ticker
		if err2 := json.Unmarshal(resp.Data, &tickers); err2 != nil {
			return nil, fmt.Errorf("parse ticker: %w (also tried array: %w)", err, err2)
		}
		if len(tickers) == 0 {
			return nil, fmt.Errorf("no ticker data for %s", symbol)
		}
		return &tickers[0], nil
	}
	return &t, nil
}

// GetBookTicker returns best bid/ask price.
func (c *Client) GetBookTicker(symbol string) (*BookTicker, error) {
	params := map[string]string{"symbol": symbol}
	resp, err := c.Request(http.MethodGet, "/openApi/swap/v2/quote/bookTicker", params)
	if err != nil {
		return nil, err
	}
	// BingX wraps in {"book_ticker": {...}}
	var wrapper bookTickerWrapper
	if err := json.Unmarshal(resp.Data, &wrapper); err != nil {
		// Fallback: try direct
		var bt BookTicker
		if err2 := json.Unmarshal(resp.Data, &bt); err2 != nil {
			return nil, fmt.Errorf("parse book ticker: %w", err)
		}
		return &bt, nil
	}
	return &wrapper.BookTicker, nil
}

// GetKlines returns OHLCV candlestick data.
func (c *Client) GetKlines(symbol, interval string, limit int) ([]Kline, error) {
	params := map[string]string{
		"symbol":   symbol,
		"interval": interval,
		"limit":    strconv.Itoa(limit),
	}
	resp, err := c.Request(http.MethodGet, "/openApi/swap/v3/quote/klines", params)
	if err != nil {
		return nil, err
	}

	// BingX swap/v3/quote/klines returns an array of objects, not array of arrays.
	// Format: [{open: "4680.6", close: "4679.5", high, low, volume, time}, ...]
	// Note: response is sorted NEWEST FIRST. Our callers expect chronological so we reverse at end.
	var raw []struct {
		Open   json.Number `json:"open"`
		Close  json.Number `json:"close"`
		High   json.Number `json:"high"`
		Low    json.Number `json:"low"`
		Volume json.Number `json:"volume"`
		Time   json.Number `json:"time"`
	}
	if err := json.Unmarshal(resp.Data, &raw); err != nil {
		return nil, fmt.Errorf("parse klines: %w", err)
	}

	klines := make([]Kline, 0, len(raw))
	for _, r := range raw {
		k := Kline{}
		k.Open, _ = r.Open.Float64()
		k.Close, _ = r.Close.Float64()
		k.High, _ = r.High.Float64()
		k.Low, _ = r.Low.Float64()
		k.Volume, _ = r.Volume.Float64()
		k.OpenTime, _ = r.Time.Int64()
		k.CloseTime = k.OpenTime // BingX returns only opening time
		klines = append(klines, k)
	}
	// Reverse to chronological order (oldest first)
	for i, j := 0, len(klines)-1; i < j; i, j = i+1, j-1 {
		klines[i], klines[j] = klines[j], klines[i]
	}
	return klines, nil
}

// GetPrice returns the latest price for a symbol.
func (c *Client) GetPrice(symbol string) (bid, ask, mid float64, err error) {
	bt, err := c.GetBookTicker(symbol)
	if err != nil {
		return 0, 0, 0, err
	}
	mid = (bt.BidPrice + bt.AskPrice) / 2
	return bt.BidPrice, bt.AskPrice, mid, nil
}
