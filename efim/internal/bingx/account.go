package bingx

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// Balance is the account balance response.
type Balance struct {
	UserID           string    `json:"userId"`
	Asset            string    `json:"asset"`
	Balance          float64   `json:"balance,string"`
	Equity           float64   `json:"equity,string"`
	AvailableMargin  float64   `json:"availableMargin,string"`
	UsedMargin       float64   `json:"usedMargin,string"`
	UnrealizedProfit FlexFloat `json:"unrealizedProfit"`
	RealisedProfit   string    `json:"realisedProfit"`
	FreezedMargin    float64   `json:"freezedMargin,string"`
}

// Position is a single open position.
type Position struct {
	Symbol           string    `json:"symbol"`
	PositionID       string    `json:"positionId"`
	PositionSide     string    `json:"positionSide"`
	PositionAmt      FlexFloat `json:"positionAmt"`
	AvgPrice         FlexFloat `json:"avgPrice"`
	UnrealizedProfit FlexFloat `json:"unrealizedProfit"`
	LiquidationPrice FlexFloat `json:"liquidationPrice"`
	Leverage         int       `json:"leverage"`
	MarginType       string    `json:"marginType"`
}

// GetBalance returns account balance and margin info.
// BingX returns data as an array of balance objects.
func (c *Client) GetBalance() (*Balance, error) {
	resp, err := c.Request(http.MethodGet, "/openApi/swap/v3/user/balance", nil)
	if err != nil {
		return nil, err
	}

	var balances []Balance
	if err := json.Unmarshal(resp.Data, &balances); err != nil {
		return nil, fmt.Errorf("parse balance: %w", err)
	}
	if len(balances) == 0 {
		return nil, fmt.Errorf("no balance data returned")
	}
	return &balances[0], nil
}

// GetPositions returns all open positions, optionally filtered by symbol.
func (c *Client) GetPositions(symbol string) ([]Position, error) {
	params := map[string]string{}
	if symbol != "" {
		params["symbol"] = symbol
	}

	resp, err := c.Request(http.MethodGet, "/openApi/swap/v2/user/positions", params)
	if err != nil {
		return nil, err
	}

	var positions []Position
	if err := json.Unmarshal(resp.Data, &positions); err != nil {
		return nil, fmt.Errorf("parse positions: %w", err)
	}
	return positions, nil
}
