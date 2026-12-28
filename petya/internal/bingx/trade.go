package bingx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

type OrderResult struct {
	OrderID      string  `json:"orderId"`
	Symbol       string  `json:"symbol"`
	Side         string  `json:"side"`
	PositionSide string  `json:"positionSide"`
	Type         string  `json:"type"`
	Price        float64 `json:"price,string"`
	Quantity     float64 `json:"quantity,string"`
	StopPrice    float64 `json:"stopPrice,string"`
	Status       string  `json:"status"`
}

type rawOrder struct {
	OrderID json.RawMessage `json:"orderId"`
}

func parseOrderID(raw json.RawMessage) string {
	s := string(raw)
	if len(s) == 0 || s == "null" {
		return ""
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func (c *Client) PlaceOrder(symbol, side, positionSide, orderType string, quantity float64, opts map[string]string) (*OrderResult, error) {
	params := map[string]string{
		"symbol":       symbol,
		"side":         side,
		"positionSide": positionSide,
		"type":         orderType,
		"quantity":     strconv.FormatFloat(quantity, 'f', -1, 64),
	}
	for k, v := range opts {
		params[k] = v
	}

	resp, err := c.Request(http.MethodPost, "/openApi/swap/v2/trade/order", params)
	if err != nil {
		return nil, err
	}

	var wrap struct {
		Order rawOrder `json:"order"`
	}
	if err := json.Unmarshal(resp.Data, &wrap); err != nil {
		return nil, fmt.Errorf("parse order result: %w", err)
	}
	return &OrderResult{OrderID: parseOrderID(wrap.Order.OrderID)}, nil
}

func (c *Client) placeOrderNoQty(symbol, side, positionSide, orderType string, opts map[string]string) (*OrderResult, error) {
	params := map[string]string{
		"symbol":       symbol,
		"side":         side,
		"positionSide": positionSide,
		"type":         orderType,
	}
	for k, v := range opts {
		params[k] = v
	}

	resp, err := c.Request(http.MethodPost, "/openApi/swap/v2/trade/order", params)
	if err != nil {
		return nil, err
	}

	var wrap struct {
		Order rawOrder `json:"order"`
	}
	if err := json.Unmarshal(resp.Data, &wrap); err != nil {
		return nil, fmt.Errorf("parse order result: %w", err)
	}
	return &OrderResult{OrderID: parseOrderID(wrap.Order.OrderID)}, nil
}

func (c *Client) PlaceMarketOrder(symbol, side, positionSide string, quantity float64) (*OrderResult, error) {
	return c.PlaceOrder(symbol, side, positionSide, "MARKET", quantity, nil)
}

func (c *Client) PlaceStopOrder(symbol, side, positionSide string, quantity, stopPrice float64) (*OrderResult, error) {
	opts := map[string]string{
		"stopPrice": strconv.FormatFloat(stopPrice, 'f', 2, 64),
	}
	return c.PlaceOrder(symbol, side, positionSide, "STOP_MARKET", quantity, opts)
}

func (c *Client) PlaceClosePositionStop(symbol, side, positionSide string, stopPrice float64) (*OrderResult, error) {
	opts := map[string]string{
		"stopPrice":      strconv.FormatFloat(stopPrice, 'f', 2, 64),
		"closePosition":  "true",
	}
	return c.placeOrderNoQty(symbol, side, positionSide, "STOP_MARKET", opts)
}

func (c *Client) PlaceTakeProfitOrder(symbol, side, positionSide string, quantity, stopPrice float64) (*OrderResult, error) {
	opts := map[string]string{
		"stopPrice": strconv.FormatFloat(stopPrice, 'f', 2, 64),
	}
	return c.PlaceOrder(symbol, side, positionSide, "TAKE_PROFIT_MARKET", quantity, opts)
}

func (c *Client) CancelOrder(symbol, orderID string) error {
	params := map[string]string{
		"symbol":  symbol,
		"orderId": orderID,
	}
	_, err := c.Request(http.MethodDelete, "/openApi/swap/v2/trade/order", params)
	return err
}

func (c *Client) CancelAllOrders(symbol string) error {
	params := map[string]string{"symbol": symbol}
	_, err := c.Request(http.MethodDelete, "/openApi/swap/v2/trade/allOpenOrders", params)
	return err
}

func (c *Client) CloseAllPositions(symbol string) error {
	params := map[string]string{"symbol": symbol}
	_, err := c.Request(http.MethodPost, "/openApi/swap/v2/trade/closeAllPositions", params)
	return err
}

func (c *Client) SetLeverage(symbol, side string, leverage int) error {
	params := map[string]string{
		"symbol":   symbol,
		"side":     side,
		"leverage": strconv.Itoa(leverage),
	}
	_, err := c.Request(http.MethodPost, "/openApi/swap/v2/trade/leverage", params)
	return err
}

func (c *Client) SetMarginType(symbol, marginType string) error {
	params := map[string]string{
		"symbol":     symbol,
		"marginType": marginType,
	}
	_, err := c.Request(http.MethodPost, "/openApi/swap/v2/trade/marginType", params)
	return err
}

func (c *Client) GetOpenOrders(symbol string) ([]OrderResult, error) {
	params := map[string]string{"symbol": symbol}
	resp, err := c.Request(http.MethodGet, "/openApi/swap/v2/trade/openOrders", params)
	if err != nil {
		return nil, err
	}

	var wrap struct {
		Orders []rawOrder `json:"orders"`
	}
	if err := json.Unmarshal(resp.Data, &wrap); err != nil {
		return nil, fmt.Errorf("parse open orders: %w", err)
	}
	out := make([]OrderResult, len(wrap.Orders))
	for i, o := range wrap.Orders {
		out[i] = OrderResult{OrderID: parseOrderID(o.OrderID)}
	}
	return out, nil
}
