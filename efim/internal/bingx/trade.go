package bingx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// OrderResult is the response from placing an order.
type OrderResult struct {
	OrderID      FlexInt   `json:"orderId"`
	Symbol       string    `json:"symbol"`
	Side         string    `json:"side"`
	PositionSide string    `json:"positionSide"`
	Type         string    `json:"type"`
	Price        FlexFloat `json:"price"`
	Quantity     FlexFloat `json:"quantity"`
	StopPrice    FlexFloat `json:"stopPrice"`
	Status       string    `json:"status"`
}

// PlaceOrder places a new perpetual swap order.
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

	var result OrderResult
	if err := json.Unmarshal(resp.Data, &result); err != nil {
		return nil, fmt.Errorf("parse order result: %w", err)
	}
	return &result, nil
}

// placeOrderNoQty sends an order WITHOUT a quantity field (required for
// closePosition=true orders, where BingX rejects the request if quantity is
// present). Used by PlaceClosePositionStop.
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

	var result OrderResult
	if err := json.Unmarshal(resp.Data, &result); err != nil {
		return nil, fmt.Errorf("parse order result: %w", err)
	}
	return &result, nil
}

// PlaceMarketOrder is a shortcut for market orders.
func (c *Client) PlaceMarketOrder(symbol, side, positionSide string, quantity float64) (*OrderResult, error) {
	return c.PlaceOrder(symbol, side, positionSide, "MARKET", quantity, nil)
}

// PlaceStopOrder places a STOP_MARKET order (for SL).
func (c *Client) PlaceStopOrder(symbol, side, positionSide string, quantity, stopPrice float64) (*OrderResult, error) {
	opts := map[string]string{
		"stopPrice": strconv.FormatFloat(stopPrice, 'f', -1, 64),
	}
	return c.PlaceOrder(symbol, side, positionSide, "STOP_MARKET", quantity, opts)
}

// PlaceClosePositionStop places a STOP_MARKET order with closePosition=true.
// This is the correct way to protect a position in hedge mode after a partial
// close: BingX triggers the SL against the ENTIRE remaining position in the
// given positionSide, regardless of current netted quantity. No quantity is
// sent — closePosition=true is incompatible with the quantity field.
//
// Why this is better than a quantity-based SL:
//  1. Not affected by netted position size from other concurrent trades
//  2. Always closes whatever remains in this positionSide on trigger
//  3. Works in hedge mode (LONG/SHORT positionSide) where reduceOnly is not accepted
func (c *Client) PlaceClosePositionStop(symbol, side, positionSide string, stopPrice float64) (*OrderResult, error) {
	opts := map[string]string{
		"stopPrice":     strconv.FormatFloat(stopPrice, 'f', -1, 64),
		"closePosition": "true",
	}
	return c.placeOrderNoQty(symbol, side, positionSide, "STOP_MARKET", opts)
}

// PlaceTakeProfitOrder places a TAKE_PROFIT_MARKET order.
func (c *Client) PlaceTakeProfitOrder(symbol, side, positionSide string, quantity, stopPrice float64) (*OrderResult, error) {
	opts := map[string]string{
		"stopPrice": strconv.FormatFloat(stopPrice, 'f', -1, 64),
	}
	return c.PlaceOrder(symbol, side, positionSide, "TAKE_PROFIT_MARKET", quantity, opts)
}

// CancelOrder cancels an order by ID.
func (c *Client) CancelOrder(symbol, orderID string) error {
	params := map[string]string{
		"symbol":  symbol,
		"orderId": orderID,
	}
	_, err := c.Request(http.MethodDelete, "/openApi/swap/v2/trade/order", params)
	return err
}

// CancelAllOrders cancels all open orders for a symbol.
func (c *Client) CancelAllOrders(symbol string) error {
	params := map[string]string{"symbol": symbol}
	_, err := c.Request(http.MethodDelete, "/openApi/swap/v2/trade/allOpenOrders", params)
	return err
}

// CloseAllPositions closes all open positions.
func (c *Client) CloseAllPositions(symbol string) error {
	params := map[string]string{"symbol": symbol}
	_, err := c.Request(http.MethodPost, "/openApi/swap/v2/trade/closeAllPositions", params)
	return err
}

// SetLeverage sets leverage for a symbol and side.
func (c *Client) SetLeverage(symbol, side string, leverage int) error {
	params := map[string]string{
		"symbol":   symbol,
		"side":     side,
		"leverage": strconv.Itoa(leverage),
	}
	_, err := c.Request(http.MethodPost, "/openApi/swap/v2/trade/leverage", params)
	return err
}

// SetMarginType sets margin type (ISOLATED or CROSSED).
func (c *Client) SetMarginType(symbol, marginType string) error {
	params := map[string]string{
		"symbol":     symbol,
		"marginType": marginType,
	}
	_, err := c.Request(http.MethodPost, "/openApi/swap/v2/trade/marginType", params)
	return err
}

// GetOpenOrders returns open orders for a symbol.
func (c *Client) GetOpenOrders(symbol string) ([]OrderResult, error) {
	params := map[string]string{"symbol": symbol}
	resp, err := c.Request(http.MethodGet, "/openApi/swap/v2/trade/openOrders", params)
	if err != nil {
		return nil, err
	}

	// BingX wraps openOrders in {"orders":[...]}. Try wrapper first, then array.
	var wrapper struct {
		Orders []OrderResult `json:"orders"`
	}
	if err := json.Unmarshal(resp.Data, &wrapper); err == nil && wrapper.Orders != nil {
		return wrapper.Orders, nil
	}
	var orders []OrderResult
	if err := json.Unmarshal(resp.Data, &orders); err != nil {
		return nil, fmt.Errorf("parse open orders: %w", err)
	}
	return orders, nil
}
