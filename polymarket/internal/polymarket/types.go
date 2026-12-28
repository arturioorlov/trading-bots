package polymarket

import "time"

// Market represents a Polymarket event/market from Gamma API
type Market struct {
	ConditionID   string    `json:"conditionId"`
	Slug          string    `json:"slug"`
	Question      string    `json:"question"`
	EndDateISO    string    `json:"endDate"`
	Active        bool      `json:"active"`
	Closed        bool      `json:"closed"`
	Resolved      bool      `json:"resolved"`
	Liquidity     float64   `json:"liquidity,string"`
	Volume        float64   `json:"volume,string"`
	OutcomePrices string    `json:"outcomePrices"` // JSON array as string e.g. "[0.65,0.35]"
	ClobTokenIDs  string    `json:"clobTokenIds"`  // JSON array as string
	NegRisk       bool      `json:"neg_risk"`
	EndDate       time.Time `json:"-"`
}

// OrderBookEntry represents a price level in the orderbook
type OrderBookEntry struct {
	Price string `json:"price"`
	Size  string `json:"size"`
}

// OrderBook represents a market's orderbook
type OrderBook struct {
	Market  string           `json:"market"`
	AssetID string           `json:"asset_id"`
	Bids    []OrderBookEntry `json:"bids"`
	Asks    []OrderBookEntry `json:"asks"`
	Hash    string           `json:"hash"`
}

// Order represents a CLOB order
type Order struct {
	Salt          string `json:"salt"`
	Maker         string `json:"maker"`
	Signer        string `json:"signer"`
	Taker         string `json:"taker"`
	TokenID       string `json:"tokenId"`
	MakerAmount   string `json:"makerAmount"`
	TakerAmount   string `json:"takerAmount"`
	Expiration    string `json:"expiration"`
	Nonce         string `json:"nonce"`
	FeeRateBps    string `json:"feeRateBps"`
	Side          string `json:"side"` // "0" = BUY, "1" = SELL
	SignatureType int    `json:"signatureType"`
	Signature     string `json:"signature"`
}

// OrderRequest is the payload to POST /order
type OrderRequest struct {
	Order     Order  `json:"order"`
	OwnerAddr string `json:"owner"`
	OrderType string `json:"orderType"` // GTC, FOK, GTD
}

// OrderResponse from POST /order
type OrderResponse struct {
	OrderID  string `json:"orderID"`
	Success  bool   `json:"success"`
	Status   string `json:"status"`
	ErrorMsg string `json:"errorMsg,omitempty"`
}

// FeeRateResponse from GET /fee-rate
type FeeRateResponse struct {
	FeeRateBps int `json:"fee_rate_bps"`
}

// TradeEvent from WebSocket
type TradeEvent struct {
	AssetID   string  `json:"asset_id"`
	Price     float64 `json:"price,string"`
	Size      float64 `json:"size,string"`
	Side      string  `json:"side"`
	Timestamp int64   `json:"timestamp"`
}

// WSMessage represents a WebSocket message
type WSMessage struct {
	EventType string      `json:"event_type"`
	Market    string      `json:"market"`
	AssetID   string      `json:"asset_id"`
	Data      interface{} `json:"data"`
}

// PriceUpdate from WebSocket market channel
type PriceUpdate struct {
	AssetID string  `json:"asset_id"`
	Price   float64 `json:"price,string"`
	Changes []struct {
		Price string `json:"price"`
		Size  string `json:"size"`
	} `json:"changes"`
}

// PositionInfo from user balance check
type PositionInfo struct {
	AssetID string  `json:"asset_id"`
	Balance float64 `json:"balance,string"`
}
