package bingx

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

// trade primitives. The existing `PlaceOrder` is kept; `OpenLongPosition`
// is a new high-level helper that performs the full SHARK opening sequence
// (set leverage → market entry → stop-loss → ladder of TP orders).

// OpenRequest describes a fresh SHARK long entry.
type OpenRequest struct {
	Symbol      string
	Quantity    float64
	StopLoss    float64
	TakeProfits []float64 // [tp1, tp2, tp3] in price terms
	TPClosePcts []int     // [50, 30, 20] — optional, defaults applied if empty
	Leverage    int
}

// OpenResult summarises the executed entry. EntryPrice is the avg fill price.
type OpenResult struct {
	OrderID    string
	EntryPrice float64
	FilledQty  float64
	SLPlaced   bool  // true when stop-loss order accepted by exchange
	SLPlaceErr error // non-nil when SL placement failed (position UNPROTECTED)
	TPsPlaced  int   // count of successfully placed TP orders (out of len(TakeProfits))
}

// OpenLongPosition opens a SHARK long position end-to-end. Order placement is
// best-effort: SL/TP failures are NOT reported as fatal because the scanner
// will retry SL placement next tick (the local position_mgr also has a
// last-line-of-defense SL check). Caller should still log unsuccessful ops.
func (c *Client) OpenLongPosition(_ context.Context, r OpenRequest) (OpenResult, error) {
	// 1) Leverage. Idempotent — BingX returns success even if already set.
	if r.Leverage > 0 {
		if err := c.SetLeverage(r.Symbol, "LONG", r.Leverage); err != nil {
			return OpenResult{}, fmt.Errorf("set leverage: %w", err)
		}
	}

	// 2) Market entry.
	res, err := c.PlaceMarketOrder(r.Symbol, "BUY", "LONG", r.Quantity)
	if err != nil {
		return OpenResult{}, fmt.Errorf("market entry: %w", err)
	}

	// 3) Stop-loss as quantity-based STOP_MARKET. closePosition=true returns

	// for STOP_MARKET. Plain qty-based STOP_MARKET works (same pattern as
	// MoveStopLoss). Track success so caller can alert if SL placement failed.
	slPlaced := false
	var slPlaceErr error
	if r.StopLoss > 0 {
		opts := map[string]string{
			"stopPrice": strconv.FormatFloat(r.StopLoss, 'f', -1, 64),
		}
		if _, err := c.PlaceOrder(r.Symbol, "SELL", "LONG", "STOP_MARKET", r.Quantity, opts); err != nil {
			slPlaceErr = err
		} else {
			slPlaced = true
		}
	}

	// 4) Take-profit ladder. Default TP close pcts mirror PosMgrConfig.
	closePcts := r.TPClosePcts
	if len(closePcts) == 0 {
		closePcts = []int{50, 30, 20}
	}
	tpsPlaced := 0
	for i, tp := range r.TakeProfits {
		if i >= len(closePcts) || closePcts[i] <= 0 {
			break
		}
		tpQty := r.Quantity * float64(closePcts[i]) / 100
		if _, err := c.PlaceTakeProfitOrder(r.Symbol, "SELL", "LONG", tpQty, tp); err != nil {
			_ = err // non-fatal but counted via tpsPlaced
		} else {
			tpsPlaced++
		}
	}

	orderID := ""
	entryPrice := 0.0
	filledQty := r.Quantity
	if res != nil {
		orderID = res.OrderID.String()
		entryPrice = float64(res.Price)
		if float64(res.Quantity) > 0 {
			filledQty = float64(res.Quantity)
		}
	}
	return OpenResult{
		OrderID:    orderID,
		EntryPrice: entryPrice,
		FilledQty:  filledQty,
		SLPlaced:   slPlaced,
		SLPlaceErr: slPlaceErr,
		TPsPlaced:  tpsPlaced,
	}, nil
}

// MoveStopLoss cancels any existing reduce-only STOP_MARKET and replaces it
// with a fresh one at newSL. Used by the BE-move and post-TP1 SL adjustments.
// Uses reduceOnly+quantity pattern (closePosition=true is not accepted on VST
// for our account mode — get error 109400 "parameter quantity or stopPrice is must").
func (c *Client) MoveStopLoss(_ context.Context, symbol string, newSL float64) error {
	open, err := c.GetOpenOrders(symbol)
	if err != nil {
		return fmt.Errorf("list open orders: %w", err)
	}
	for _, o := range open {
		if o.Type == "STOP_MARKET" {
			if cerr := c.CancelOrder(symbol, o.OrderID.String()); cerr != nil {
				_ = cerr
			}
		}
	}

	// Need the open position quantity for reduceOnly SL
	pos, err := c.GetPosition(context.Background(), symbol)
	if err != nil {
		return fmt.Errorf("get position for SL qty: %w", err)
	}
	if pos == nil || float64(pos.PositionAmt) <= 0 {
		return fmt.Errorf("no LONG position to protect")
	}
	qty := float64(pos.PositionAmt)

	opts := map[string]string{
		"stopPrice": strconv.FormatFloat(newSL, 'f', -1, 64),
	}
	if _, err := c.PlaceOrder(symbol, "SELL", "LONG", "STOP_MARKET", qty, opts); err != nil {
		return fmt.Errorf("place new SL: %w", err)
	}
	return nil
}

// PartialClose sends a reduce-only market sell for `qty` of the LONG side.
// Returns the avg exit price reported by BingX for PnL computation.
func (c *Client) PartialClose(_ context.Context, symbol string, qty float64) (float64, error) {
	params := map[string]string{
		"symbol":       symbol,
		"side":         "SELL",
		"positionSide": "LONG",
		"type":         "MARKET",
		"quantity":     strconv.FormatFloat(qty, 'f', -1, 64),
	}
	resp, err := c.Request(http.MethodPost, "/openApi/swap/v2/trade/order", params)
	if err != nil {
		return 0, err
	}
	var r struct {
		Order struct {
			AvgPrice string `json:"avgPrice"`
		} `json:"order"`
	}
	// BingX wraps under "data" at the Response layer; resp.Data is the payload.
	if err := json.Unmarshal(resp.Data, &r); err != nil {
		// Some endpoints return the order at the top of Data, not nested.
		var direct struct {
			AvgPrice string `json:"avgPrice"`
		}
		if err2 := json.Unmarshal(resp.Data, &direct); err2 == nil && direct.AvgPrice != "" {
			v, _ := strconv.ParseFloat(direct.AvgPrice, 64)
			return v, nil
		}
		return 0, fmt.Errorf("partial close parse: %w", err)
	}
	v, _ := strconv.ParseFloat(r.Order.AvgPrice, 64)
	return v, nil
}

// GetPosition returns the single LONG-side position for a symbol (or nil if
// flat). Filters from the multi-side response.
func (c *Client) GetPosition(_ context.Context, symbol string) (*Position, error) {
	all, err := c.GetPositions(symbol)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].PositionSide == "LONG" && all[i].PositionAmt > 0 {
			return &all[i], nil
		}
	}
	return nil, nil
}

// AccountBalance is the scanner-friendly wrapper that returns the float total
// equity directly (instead of the Balance struct). Equity (not Balance)
// because we want the post-PnL view of capital.
func (c *Client) AccountBalance(_ context.Context) (float64, error) {
	bal, err := c.GetBalance()
	if err != nil {
		return 0, err
	}
	return bal.Equity, nil
}

// FundingRate fetches the current 8h funding rate for a symbol via the
// premium-index endpoint. Returned as a percentage (e.g. -0.01 for -1bp).
func (c *Client) FundingRate(_ context.Context, symbol string) (float64, error) {
	params := map[string]string{"symbol": symbol}
	resp, err := c.Request(http.MethodGet, "/openApi/swap/v2/quote/premiumIndex", params)
	if err != nil {
		return 0, err
	}
	// BingX returns either a single object or array depending on params.
	var single struct {
		LastFundingRate string `json:"lastFundingRate"`
	}
	if err := json.Unmarshal(resp.Data, &single); err == nil && single.LastFundingRate != "" {
		v, _ := strconv.ParseFloat(single.LastFundingRate, 64)
		return v * 100, nil
	}
	var arr []struct {
		Symbol          string `json:"symbol"`
		LastFundingRate string `json:"lastFundingRate"`
	}
	if err := json.Unmarshal(resp.Data, &arr); err != nil {
		return 0, fmt.Errorf("funding parse: %w", err)
	}
	for _, e := range arr {
		if e.Symbol == symbol {
			v, _ := strconv.ParseFloat(e.LastFundingRate, 64)
			return v * 100, nil
		}
	}
	return 0, nil
}
