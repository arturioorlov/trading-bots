package coinalyze

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// toCoinalyze converts our canonical symbol form (e.g. "TAO-USDT") to the
// Coinalyze aggregated-feed identifier ("TAOUSDT_PERP.A"): drop the dash,
// append "_PERP.A".
func toCoinalyze(s string) string {
	return strings.ReplaceAll(s, "-", "") + "_PERP.A"
}

// fromCoinalyze maps "TAOUSDT_PERP.A" back to canonical "TAO-USDT" by
// looking it up against the request list (we cannot mechanically know where
// to re-insert the dash, so callers pass the original list as the index).
func fromCoinalyze(coinalyzeSym string, want []string) string {
	stripped := strings.TrimSuffix(coinalyzeSym, "_PERP.A")
	for _, w := range want {
		if strings.ReplaceAll(w, "-", "") == stripped {
			return w
		}
	}
	return coinalyzeSym
}

// OI returns the latest aggregated open-interest values for the given symbols.
// Coinalyze identifies aggregated-perp symbols as e.g. "BTCUSDT_PERP.A"; we
// translate from our canonical "BTC-USDT" form transparently so callers
// receive results keyed by the canonical name they asked for.
func (c *Client) OI(ctx context.Context, symbols []string) (map[string]OIPoint, error) {
	if len(symbols) == 0 {
		return map[string]OIPoint{}, nil
	}
	withSuffix := make([]string, len(symbols))
	for i, s := range symbols {
		withSuffix[i] = toCoinalyze(s)
	}
	url := fmt.Sprintf("%s/v1/open-interest?symbols=%s&convert_to_usd=true&api_key=%s",
		c.baseURL, strings.Join(withSuffix, ","), c.apiKey)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := c.httpc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("coinalyze OI: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("coinalyze OI HTTP %d: %s", resp.StatusCode, string(body))
	}

	var arr []OIPoint
	if err := json.NewDecoder(resp.Body).Decode(&arr); err != nil {
		return nil, fmt.Errorf("coinalyze OI decode: %w", err)
	}

	out := make(map[string]OIPoint, len(arr))
	for _, p := range arr {
		key := fromCoinalyze(p.Symbol, symbols)
		out[key] = p
	}
	return out, nil
}
