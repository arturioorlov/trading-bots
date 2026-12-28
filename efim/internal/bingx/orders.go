package bingx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// OrderDetail represents a historical/filled order with realized profit and commission.
// Returned by /openApi/swap/v2/trade/allOrders.
type OrderDetail struct {
	OrderID      int64     `json:"orderId"`
	Symbol       string    `json:"symbol"`
	Side         string    `json:"side"`
	PositionSide string    `json:"positionSide"`
	Type         string    `json:"type"`
	Status       string    `json:"status"`
	OrigQty      FlexFloat `json:"origQty"`
	ExecutedQty  FlexFloat `json:"executedQty"`
	AvgPrice     FlexFloat `json:"avgPrice"`
	Profit       FlexFloat `json:"profit"`
	Commission   FlexFloat `json:"commission"`
	Time         int64     `json:"time"`
	UpdateTime   int64     `json:"updateTime"`
}

// GetOrders fetches historical orders for a symbol within a time window.
// Used to reconcile real PnL (profit + commission) after a close, since BingX
// records the actual fill price and fees that local mid-price calculations miss.
func (c *Client) GetOrders(symbol string, startTimeMs, endTimeMs int64) ([]OrderDetail, error) {
	params := map[string]string{
		"symbol":    symbol,
		"startTime": strconv.FormatInt(startTimeMs, 10),
		"endTime":   strconv.FormatInt(endTimeMs, 10),
	}
	resp, err := c.Request(http.MethodGet, "/openApi/swap/v2/trade/allOrders", params)
	if err != nil {
		return nil, err
	}
	var wrapper struct {
		Orders []OrderDetail `json:"orders"`
	}
	if err := json.Unmarshal(resp.Data, &wrapper); err != nil {
		return nil, fmt.Errorf("parse orders: %w", err)
	}
	return wrapper.Orders, nil
}

// FindOrderByID returns the order with matching orderId from a slice, or nil if not found.
func FindOrderByID(orders []OrderDetail, orderID string) *OrderDetail {
	wanted, err := strconv.ParseInt(orderID, 10, 64)
	if err != nil {
		return nil
	}
	for i := range orders {
		if orders[i].OrderID == wanted {
			return &orders[i]
		}
	}
	return nil
}
