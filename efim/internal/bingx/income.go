package bingx

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

type incomeRecord struct {
	Symbol     string `json:"symbol"`
	IncomeType string `json:"incomeType"`
	Income     string `json:"income"`
	TimeMs     int64  `json:"time"`
}

// RealizedPnLNet sums REALIZED_PNL + COMMISSION + FUNDING_FEE for a symbol
// within [from, to]. Returns the net realized PnL after fees and funding —
// positive for profit, negative for loss. This matches what BingX shows on
// the user's "income" tab and is the source of truth for daily PnL.
func (c *Client) RealizedPnLNet(symbol string, from, to time.Time) (float64, error) {
	params := map[string]string{
		"symbol":    symbol,
		"startTime": strconv.FormatInt(from.UnixMilli(), 10),
		"endTime":   strconv.FormatInt(to.UnixMilli(), 10),
		"limit":     "1000",
	}
	resp, err := c.Request(http.MethodGet, "/openApi/swap/v2/user/income", params)
	if err != nil {
		return 0, err
	}

	var records []incomeRecord
	if err := json.Unmarshal(resp.Data, &records); err != nil {
		return 0, fmt.Errorf("parse income: %w", err)
	}

	var sum float64
	for _, r := range records {
		switch r.IncomeType {
		case "REALIZED_PNL", "COMMISSION", "FUNDING_FEE":
			v, perr := strconv.ParseFloat(r.Income, 64)
			if perr != nil {
				continue
			}
			sum += v
		}
	}
	return sum, nil
}

// DailyRealizedPnLNet sums net realized PnL for the current UTC day so far.
// "Yesterday's" PnL: pass the day boundaries explicitly via RealizedPnLNet.
func (c *Client) DailyRealizedPnLNet(symbol string) (float64, error) {
	now := time.Now().UTC()
	from := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return c.RealizedPnLNet(symbol, from, now)
}
