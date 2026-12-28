package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	_ "github.com/lib/pq"
)

const (
	clobAPI = "https://clob.polymarket.com"
)

func main() {
	dsn := os.Getenv("POLY_DATABASE_DSN")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "POLY_DATABASE_DSN is required")
		os.Exit(1)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "db: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()

	ctx := context.Background()

	rows, err := db.QueryContext(ctx, `SELECT DISTINCT token_id FROM positions WHERE status='open'`)
	if err != nil {
		fmt.Fprintf(os.Stderr, "query: %v\n", err)
		os.Exit(1)
	}
	var tokens []string
	for rows.Next() {
		var t string
		rows.Scan(&t)
		tokens = append(tokens, t)
	}
	rows.Close()

	fmt.Printf("Updating prices for %d tokens...\n", len(tokens))

	client := &http.Client{Timeout: 10 * time.Second}
	updated := 0
	errors := 0

	for i, token := range tokens {
		price, err := getPrice(ctx, client, token)
		if err != nil {
			errors++
			if errors < 5 {
				fmt.Printf("  [%d/%d] error for %s...: %v\n", i+1, len(tokens), token[:20], err)
			}
			continue
		}

		res, err := db.ExecContext(ctx, `
			UPDATE positions 
			SET current_price = $1, unrealized_pnl = ($1 - avg_price) * size
			WHERE token_id = $2 AND status = 'open'`, price, token)
		if err == nil {
			n, _ := res.RowsAffected()
			updated += int(n)
		}

		time.Sleep(50 * time.Millisecond)

		if (i+1)%100 == 0 {
			fmt.Printf("  [%d/%d] updated %d positions, %d errors\n", i+1, len(tokens), updated, errors)
		}
	}

	fmt.Printf("\nDone! Updated %d positions, %d errors out of %d tokens\n", updated, errors, len(tokens))

	brows, _ := db.QueryContext(ctx, `
		SELECT bot_name, 
			COUNT(*) as positions,
			COALESCE(SUM(avg_price * size), 0)::numeric(12,2) as invested,
			COALESCE(SUM(unrealized_pnl), 0)::numeric(12,2) as unrealized_pnl,
			COALESCE(SUM(current_price * size), 0)::numeric(12,2) as current_value
		FROM positions WHERE status='open' AND current_price IS NOT NULL
		GROUP BY bot_name`)
	if brows != nil {
		defer brows.Close()
		fmt.Println("\nBot         | Positions | Invested    | Current     | Unrealized PnL")
		fmt.Println("------------|-----------|-------------|-------------|---------------")
		for brows.Next() {
			var name string
			var pos int
			var inv, upnl, val float64
			brows.Scan(&name, &pos, &inv, &upnl, &val)
			fmt.Printf("%-11s | %9d | $%10.2f | $%10.2f | $%10.2f\n", name, pos, inv, val, upnl)
		}
	}
}

func getPrice(ctx context.Context, client *http.Client, tokenID string) (float64, error) {
	u := fmt.Sprintf("%s/midpoint?token_id=%s", clobAPI, tokenID)
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, fmt.Errorf("status %d", resp.StatusCode)
	}
	var result struct {
		Mid string `json:"mid"`
	}
	json.NewDecoder(resp.Body).Decode(&result)
	var price float64
	fmt.Sscanf(result.Mid, "%f", &price)
	return price, nil
}
