package bingx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

type OrderDetail struct {
	OrderID      int64   `json:"orderId"`
	Symbol       string  `json:"symbol"`
	Side         string  `json:"side"`
	PositionSide string  `json:"positionSide"`
	Type         string  `json:"type"`
	Status       string  `json:"status"`
	OrigQty      float64 `json:"origQty,string"`
	ExecutedQty  float64 `json:"executedQty,string"`
	AvgPrice     float64 `json:"avgPrice,string"`
	Profit       float64 `json:"profit,string"`
	Commission   float64 `json:"commission,string"`
	Time         int64   `json:"time"`
	UpdateTime   int64   `json:"updateTime"`
}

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
