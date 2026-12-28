package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	_ "github.com/lib/pq"
)

const (
	whaleAPI       = "https://data-api.polymarket.com/v1/positions?user=%s&sizeThreshold=0.1"
	gammaAPI       = "https://gamma-api.polymarket.com/markets?condition_id=%s"
	rateLimitDelay = 150 * time.Millisecond
)

type Position struct {
	ID       int64
	MarketID string
	TokenID  string
	Side     string
	Size     float64
	AvgPrice float64
}

type WhalePosition struct {
	ConditionID string  `json:"conditionId"`
	Asset       string  `json:"asset"`
	Size        float64 `json:"size"`
}

type GammaMarket struct {
	ConditionID   string `json:"condition_id"`
	Closed        bool   `json:"closed"`
	Resolved      bool   `json:"resolved"`
	OutcomePrices string `json:"outcome_prices"`
	ClobTokenIDs  string `json:"clob_token_ids"`
	Question      string `json:"question"`
}

func main() {
	log.SetFlags(log.Ltime)

	dsn := os.Getenv("POLY_DATABASE_DSN")
	if dsn == "" {
		log.Fatal("POLY_DATABASE_DSN is required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatalf("DB connect error: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		log.Fatalf("DB ping error: %v", err)
	}
	log.Println("✅ Connected to DB")

	// 1. Load our open positions
	positions, err := loadPositions(db)
	if err != nil {
		log.Fatalf("Load positions error: %v", err)
	}
	log.Printf("📊 Loaded %d open positions", len(positions))

	// 2. Load whale addresses
	whales, err := loadWhales(db)
	if err != nil {
		log.Fatalf("Load whales error: %v", err)
	}
	log.Printf("🐋 Loaded %d active whale addresses", len(whales))

	// 3. Fetch all whale positions and build combined set
	whaleSet := make(map[string]bool)
	for i, addr := range whales {
		log.Printf("  Fetching whale %d/%d: %s...", i+1, len(whales), addr[:10])
		wps, err := fetchWhalePositions(addr)
		if err != nil {
			log.Printf("  ⚠️  Error fetching whale %s: %v (skipping)", addr[:10], err)
			continue
		}
		count := 0
		for _, wp := range wps {
			key := wp.ConditionID + ":" + wp.Asset
			whaleSet[key] = true
			count++
		}
		log.Printf("    → %d positions", count)
		time.Sleep(rateLimitDelay)
	}
	log.Printf("🔑 Total unique whale position keys: %d", len(whaleSet))

	// 4. Find orphaned positions
	var orphaned []Position
	for _, p := range positions {
		key := p.MarketID + ":" + p.TokenID
		if !whaleSet[key] {
			orphaned = append(orphaned, p)
		}
	}
	log.Printf("🔍 Found %d orphaned positions (no whale holds them)", len(orphaned))
	log.Printf("🔍 %d positions still held by whales", len(positions)-len(orphaned))

	if len(orphaned) == 0 {
		log.Println("✅ Nothing to clean up!")
		return
	}

	// 5. Fetch gamma data — group by unique market_id
	marketIDs := make(map[string]bool)
	for _, p := range orphaned {
		marketIDs[p.MarketID] = true
	}

	gammaCache := make(map[string]*GammaMarket)
	i := 0
	total := len(marketIDs)
	for mid := range marketIDs {
		i++
		if i%50 == 0 {
			log.Printf("  Fetching gamma %d/%d...", i, total)
		}
		gm, err := fetchGammaMarket(mid)
		if err != nil {
			// silent for "no market found"
			continue
		}
		gammaCache[mid] = gm
		time.Sleep(rateLimitDelay)
	}
	log.Printf("📡 Fetched gamma data for %d/%d markets", len(gammaCache), total)

	// 6. Close orphaned positions — one tx per position for resilience
	var (
		closedCount   int
		resolvedCount int
		sellCount     int
		totalPnL      float64
		freedBalance  float64
		errors        int
	)

	for _, p := range orphaned {
		gm := gammaCache[p.MarketID]

		var closePrice float64
		var reason string
		var tradeSide string // must fit varchar(4): SELL

		if gm != nil && gm.Resolved {
			settlement, err := getSettlementPrice(gm, p.TokenID)
			if err != nil {
				errors++
				continue
			}
			closePrice = settlement
			reason = "RESOLVED"
			tradeSide = "SELL"
			resolvedCount++
		} else if gm != nil && gm.Closed && !gm.Resolved {
			settlement, err := getSettlementPrice(gm, p.TokenID)
			if err != nil {
				closePrice = 0.5
				reason = "CLOSED_UNRESOLVED"
			} else {
				closePrice = settlement
				reason = "CLOSED"
			}
			tradeSide = "SELL"
			resolvedCount++
		} else {
			if gm != nil {
				cp, err := getCurrentPrice(gm, p.TokenID)
				if err != nil {
					closePrice = 0.5
					reason = "WHALE_EXIT_NO_PRICE"
				} else {
					closePrice = cp
					reason = "WHALE_EXIT"
				}
			} else {
				closePrice = 0.5
				reason = "WHALE_EXIT_NO_DATA"
			}
			tradeSide = "SELL"
			sellCount++
		}

		pnl := (closePrice - p.AvgPrice) * p.Size
		proceeds := closePrice * p.Size
		totalPnL += pnl
		freedBalance += proceeds

		// Individual transaction per position
		tx, err := db.Begin()
		if err != nil {
			log.Printf("  ⚠️  Begin tx error for position %d: %v", p.ID, err)
			errors++
			continue
		}

		metadata := fmt.Sprintf(`{"reason":"%s","cleanup":"2026-04-01"}`, reason)

		_, err = tx.Exec(`
			INSERT INTO trades (bot_name, market_id, token_id, side, price, size, pnl, status, dry_run, metadata, filled_at)
			VALUES ('copy', $1, $2, $3, $4, $5, $6, 'filled', false, $7, NOW())`,
			p.MarketID, p.TokenID, tradeSide, closePrice, p.Size, pnl, metadata)
		if err != nil {
			tx.Rollback()
			log.Printf("  ⚠️  Insert trade error for position %d: %v", p.ID, err)
			errors++
			continue
		}

		_, err = tx.Exec(`
			UPDATE positions SET status='closed', closed_at=NOW(), current_price=$1, unrealized_pnl=$2
			WHERE id=$3`,
			closePrice, pnl, p.ID)
		if err != nil {
			tx.Rollback()
			log.Printf("  ⚠️  Close position error for %d: %v", p.ID, err)
			errors++
			continue
		}

		if err := tx.Commit(); err != nil {
			log.Printf("  ⚠️  Commit error for %d: %v", p.ID, err)
			errors++
			continue
		}

		closedCount++

		if closedCount <= 50 {
			q := ""
			if gm != nil {
				q = truncate(gm.Question, 60)
			}
			fmt.Printf("  %-22s | PnL: %+8.4f | price: %.4f→%.4f | size: %.2f | %s\n",
				reason, pnl, p.AvgPrice, closePrice, p.Size, q)
		} else if closedCount == 51 {
			fmt.Println("  ... (truncating detailed output, see summary below)")
		}
	}

	// Summary
	fmt.Println()
	fmt.Println("═══════════════════════════════════════════════════════")
	fmt.Println("                   CLEANUP SUMMARY")
	fmt.Println("═══════════════════════════════════════════════════════")
	fmt.Printf("  Total open positions:     %d\n", len(positions))
	fmt.Printf("  Still held by whales:     %d\n", len(positions)-len(orphaned))
	fmt.Printf("  Orphaned (no whale):      %d\n", len(orphaned))
	fmt.Printf("  Closed successfully:      %d\n", closedCount)
	fmt.Printf("    - Resolved markets:     %d\n", resolvedCount)
	fmt.Printf("    - Whale exits (sold):   %d\n", sellCount)
	fmt.Printf("  Errors:                   %d\n", errors)
	fmt.Printf("  Remaining open:           %d\n", len(positions)-closedCount)
	fmt.Println("───────────────────────────────────────────────────────")
	fmt.Printf("  Total PnL:                %+.4f USDC\n", totalPnL)
	fmt.Printf("  Freed balance (proceeds): %.4f USDC\n", freedBalance)
	fmt.Println("═══════════════════════════════════════════════════════")
}

func loadPositions(db *sql.DB) ([]Position, error) {
	rows, err := db.Query(`
		SELECT id, market_id, token_id, side, size, avg_price
		FROM positions
		WHERE bot_name='copy' AND status='open'
		ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []Position
	for rows.Next() {
		var p Position
		if err := rows.Scan(&p.ID, &p.MarketID, &p.TokenID, &p.Side, &p.Size, &p.AvgPrice); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

func loadWhales(db *sql.DB) ([]string, error) {
	rows, err := db.Query(`SELECT address FROM whale_wallets WHERE active=true`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []string
	for rows.Next() {
		var addr string
		if err := rows.Scan(&addr); err != nil {
			return nil, err
		}
		result = append(result, addr)
	}
	return result, rows.Err()
}

func fetchWhalePositions(address string) ([]WhalePosition, error) {
	var allPositions []WhalePosition
	pageSize := 500
	offset := 0

	for {
		url := fmt.Sprintf(whaleAPI+"&limit=%d&offset=%d", address, pageSize, offset)
		resp, err := http.Get(url)
		if err != nil {
			return nil, err
		}

		if resp.StatusCode != 200 {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			return nil, fmt.Errorf("status %d: %.200s", resp.StatusCode, string(body))
		}

		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}

		var page []WhalePosition
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, fmt.Errorf("unmarshal error: %v", err)
		}

		allPositions = append(allPositions, page...)

		if len(page) < pageSize {
			break // last page
		}
		offset += pageSize
		time.Sleep(rateLimitDelay)
	}

	return allPositions, nil
}

func fetchGammaMarket(conditionID string) (*GammaMarket, error) {
	resp, err := http.Get(fmt.Sprintf(gammaAPI, conditionID))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var markets []GammaMarket
	if err := json.Unmarshal(body, &markets); err != nil {
		return nil, fmt.Errorf("unmarshal error: %v", err)
	}

	if len(markets) == 0 {
		return nil, fmt.Errorf("no market found")
	}
	return &markets[0], nil
}

func getSettlementPrice(gm *GammaMarket, tokenID string) (float64, error) {
	var prices []string
	if err := json.Unmarshal([]byte(gm.OutcomePrices), &prices); err != nil {
		return 0, fmt.Errorf("parse outcome_prices: %v", err)
	}

	var tokenIDs []string
	if err := json.Unmarshal([]byte(gm.ClobTokenIDs), &tokenIDs); err != nil {
		return 0, fmt.Errorf("parse clob_token_ids: %v", err)
	}

	for i, tid := range tokenIDs {
		if tid == tokenID && i < len(prices) {
			var price float64
			fmt.Sscanf(prices[i], "%f", &price)
			return price, nil
		}
	}
	return 0, fmt.Errorf("token %s not found in market", tokenID)
}

func getCurrentPrice(gm *GammaMarket, tokenID string) (float64, error) {
	return getSettlementPrice(gm, tokenID)
}

func truncate(s string, maxLen int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > maxLen {
		return s[:maxLen] + "..."
	}
	return s
}
