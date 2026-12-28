package bingx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

type Ticker struct {
	Symbol      string  `json:"symbol"`
	LastPrice   float64 `json:"lastPrice,string"`
	BidPrice    float64 `json:"bidPrice,string"`
	AskPrice    float64 `json:"askPrice,string"`
	HighPrice   float64 `json:"highPrice,string"`
	LowPrice    float64 `json:"lowPrice,string"`
	Volume      float64 `json:"volume,string"`
	PriceChange float64 `json:"priceChange,string"`
	PriceChangePct float64 `json:"priceChangePercent,string"`
}

type Kline struct {
	OpenTime  int64
	Open      float64
	High      float64
	Low       float64
	Close     float64
	Volume    float64
	CloseTime int64
}

type BookTicker struct {
	Symbol   string  `json:"symbol"`
	BidPrice float64 `json:"bid_price"`
	BidQty   float64 `json:"bid_qty"`
	AskPrice float64 `json:"ask_price"`
	AskQty   float64 `json:"ask_qty"`
}

type bookTickerWrapper struct {
	BookTicker BookTicker `json:"book_ticker"`
}

func (c *Client) GetTicker(symbol string) (*Ticker, error) {
	params := map[string]string{"symbol": symbol}
	resp, err := c.Request(http.MethodGet, "/openApi/swap/v2/quote/ticker", params)
	if err != nil {
		return nil, err
	}
	var t Ticker
	if err := json.Unmarshal(resp.Data, &t); err != nil {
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

func (c *Client) GetBookTicker(symbol string) (*BookTicker, error) {
	params := map[string]string{"symbol": symbol}
	resp, err := c.Request(http.MethodGet, "/openApi/swap/v2/quote/bookTicker", params)
	if err != nil {
		return nil, err
	}
	var wrapper bookTickerWrapper
	if err := json.Unmarshal(resp.Data, &wrapper); err != nil {
		var bt BookTicker
		if err2 := json.Unmarshal(resp.Data, &bt); err2 != nil {
			return nil, fmt.Errorf("parse book ticker: %w", err)
		}
		return &bt, nil
	}
	return &wrapper.BookTicker, nil
}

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

	var raw []struct {
		Open   string
		High   string
		Low    string
		Close  string
		Volume string
		Time   json.Number
	}
	if err := json.Unmarshal(resp.Data, &raw); err != nil {
		return nil, fmt.Errorf("parse klines: %w", err)
	}

	var klines []Kline
	for i := len(raw) - 1; i >= 0; i-- {
		r := raw[i]
		k := Kline{}
		k.OpenTime, _ = r.Time.Int64()
		k.Open, _ = strconv.ParseFloat(r.Open, 64)
		k.High, _ = strconv.ParseFloat(r.High, 64)
		k.Low, _ = strconv.ParseFloat(r.Low, 64)
		k.Close, _ = strconv.ParseFloat(r.Close, 64)
		k.Volume, _ = strconv.ParseFloat(r.Volume, 64)
		k.CloseTime = k.OpenTime
		klines = append(klines, k)
	}
	return klines, nil
}

func (c *Client) GetPrice(symbol string) (bid, ask, mid float64, err error) {
	bt, err := c.GetBookTicker(symbol)
	if err != nil {
		return 0, 0, 0, err
	}
	mid = (bt.BidPrice + bt.AskPrice) / 2
	return bt.BidPrice, bt.AskPrice, mid, nil
}
