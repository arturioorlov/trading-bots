package polymarket

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// PostOrder submits a signed order to the CLOB
func (c *Client) PostOrder(ctx context.Context, order *OrderRequest) (*OrderResponse, error) {
	body, err := json.Marshal(order)
	if err != nil {
		return nil, fmt.Errorf("marshal order: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", CLOBAPIBase+"/order", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	// Add L2 auth headers
	c.auth.SignRequest(req, string(body))

	resp, err := c.clob.Do(req)
	if err != nil {
		return nil, fmt.Errorf("post order: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("post order status %d: %s", resp.StatusCode, string(respBody))
	}

	var result OrderResponse
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("decode order response: %w", err)
	}

	return &result, nil
}

// CancelOrder cancels an open order by ID
func (c *Client) CancelOrder(ctx context.Context, orderID string) error {
	body := fmt.Sprintf(`{"orderID":"%s"}`, orderID)

	req, err := http.NewRequestWithContext(ctx, "DELETE", CLOBAPIBase+"/order", bytes.NewReader([]byte(body)))
	if err != nil {
		return err
	}

	c.auth.SignRequest(req, body)

	resp, err := c.clob.Do(req)
	if err != nil {
		return fmt.Errorf("cancel order: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("cancel order status %d: %s", resp.StatusCode, string(respBody))
	}

	return nil
}

// CancelAll cancels all open orders
func (c *Client) CancelAll(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "DELETE", CLOBAPIBase+"/cancel-all", nil)
	if err != nil {
		return err
	}

	c.auth.SignRequest(req, "")

	resp, err := c.clob.Do(req)
	if err != nil {
		return fmt.Errorf("cancel all: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("cancel all status %d: %s", resp.StatusCode, string(respBody))
	}

	return nil
}

// GetOpenOrders returns the user's open orders
func (c *Client) GetOpenOrders(ctx context.Context, marketID string) ([]json.RawMessage, error) {
	u := CLOBAPIBase + "/orders"
	if marketID != "" {
		u += "?market=" + marketID
	}

	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}

	c.auth.SignRequest(req, "")

	resp, err := c.clob.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get open orders: %w", err)
	}
	defer resp.Body.Close()

	var orders []json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&orders); err != nil {
		return nil, fmt.Errorf("decode orders: %w", err)
	}

	return orders, nil
}

// GetBalanceAllowance checks the user's USDC balance and allowance
func (c *Client) GetBalanceAllowance(ctx context.Context) (float64, float64, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", CLOBAPIBase+"/balance-allowance", nil)
	if err != nil {
		return 0, 0, err
	}

	c.auth.SignRequest(req, "")

	resp, err := c.clob.Do(req)
	if err != nil {
		return 0, 0, fmt.Errorf("get balance: %w", err)
	}
	defer resp.Body.Close()

	var result struct {
		Balance   float64 `json:"balance,string"`
		Allowance float64 `json:"allowance,string"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, 0, fmt.Errorf("decode balance: %w", err)
	}

	return result.Balance, result.Allowance, nil
}
