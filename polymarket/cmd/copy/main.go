package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"example.com/trading-bots/polymarket/internal/circuit"
	"example.com/trading-bots/polymarket/internal/config"
	"example.com/trading-bots/polymarket/internal/db"
	"example.com/trading-bots/polymarket/internal/logger"
	"example.com/trading-bots/polymarket/internal/polymarket"
)

func main() {
	configPath := flag.String("config", "configs/copy.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.LoadConfig(*configPath)
	if err != nil {
		panic("load config: " + err.Error())
	}

	log := logger.New("copy", logger.ParseLevel(cfg.LogLevel))
	log.Info("🐋 Copy Trader starting (mode: %s)", cfg.GetMode())

	database, err := db.New(cfg.Database, log)
	if err != nil {
		log.Fatal("database: %v", err)
	}
	defer database.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_ = database.UpdateBotState(ctx, "copy", "running", 0, 0, 0)

	breaker := circuit.New("copy", cfg.CircuitBreaker, database, log)
	breaker.OnTrip(func() {
		log.Error("🚨 Circuit breaker tripped — stopping copy trader")
		cancel()
	})

	client := polymarket.NewClient(nil, log)

	var sim *polymarket.SimEngine
	if cfg.DryRun {
		sim = polymarket.NewSimEngine(cfg.Sim, client, database, log)
		log.Info("💰 Sim mode: starting balance $%.2f", cfg.Sim.InitialBalance)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		log.Info("shutdown signal received")
		cancel()
	}()

	if err := runCopy(ctx, cfg, client, sim, database, breaker, log); err != nil {
		if ctx.Err() == nil {
			log.Error("copy trader error: %v", err)
		}
	}

	_ = database.UpdateBotState(context.Background(), "copy", "stopped", 0, 0, 0)
	log.Info("🐋 Copy Trader stopped")
}

// WhalePosition tracks a whale's known position
type WhalePosition struct {
	MarketSlug string
	TokenID    string
	Size       float64
	AvgPrice   float64
	FullExit   bool // whale completely exited this position
}

// WhaleSnapshot is a point-in-time view of a whale's portfolio
type WhaleSnapshot struct {
	Address   string
	Positions map[string]WhalePosition // key: conditionID+tokenID
	FetchedAt time.Time
}

// DataAPIPosition from the Polymarket Data API v1
type DataAPIPosition struct {
	ProxyWallet  string  `json:"proxyWallet"`
	Asset        string  `json:"asset"`
	ConditionID  string  `json:"conditionId"`
	Size         float64 `json:"size"`
	AvgPrice     float64 `json:"avgPrice"`
	InitialValue float64 `json:"initialValue"`
	CurrentValue float64 `json:"currentValue"`
	CashPnl      float64 `json:"cashPnl"`
	Outcome      string  `json:"outcome"`
	Market       string  `json:"market"` // slug or question
}

func runCopy(ctx context.Context, cfg *config.BotConfig, client *polymarket.Client,
	sim *polymarket.SimEngine, database *db.DB, breaker *circuit.Breaker, log *logger.Logger) error {

	if cfg.Copy == nil {
		log.Fatal("copy config missing")
		return nil
	}

	cc := cfg.Copy
	if cc.Proportional {
		log.Info("config: PROPORTIONAL mode, our_balance=$%.0f, min_stake=$%.2f, delay=%dms, max_daily=$%.0f",
			cc.OurBalance, cc.MinCopyStake, cc.MinDelayMs, cc.MaxDailySpend)
	} else {
		log.Info("config: fixed_stake=$%.2f, multiplier=%.3fx, max_per_trade=$%.2f, delay=%dms, max_daily=$%.0f",
			cc.FixedStake, cc.CopyMultiplier, cc.MaxCopyPerTrade, cc.MinDelayMs, cc.MaxDailySpend)
	}

	// Load whale wallets from DB
	whales, err := database.GetActiveWhaleWallets(ctx)
	if err != nil {
		return fmt.Errorf("load whales: %w", err)
	}

	// Also add from config
	for _, addr := range cc.Watchlist {
		found := false
		for _, w := range whales {
			if strings.EqualFold(w.Address, addr) {
				found = true
				break
			}
		}
		if !found {
			whales = append(whales, db.WhaleWallet{
				Address:         addr,
				Label:           "config",
				CopyMultiplier:  cc.CopyMultiplier,
				MaxCopyPerTrade: cc.MaxCopyPerTrade,
			})
		}
	}

	if len(whales) == 0 {
		log.Warn("no whale wallets configured — copy trader idle")
		log.Info("add wallets via DB: INSERT INTO whale_wallets (address, label, active) VALUES ('0x...', 'whale1', true)")
		// Still run — wait for wallets to be added
	}

	log.Info("tracking %d whale wallets", len(whales))
	for _, w := range whales {
		log.Info("  🐋 %s (%s) — %.2fx, max $%.0f", w.Address[:10]+"...", w.Label, w.CopyMultiplier, w.MaxCopyPerTrade)
	}

	// Previous snapshots for diff detection
	var mu sync.Mutex
	prevSnapshots := make(map[string]*WhaleSnapshot)
	dailySpend := 0.0
	tradesToday := 0

	// Scan loop
	scanTicker := time.NewTicker(15 * time.Second)
	circuitTicker := time.NewTicker(60 * time.Second)
	reportTicker := time.NewTicker(5 * time.Minute)
	priceTicker := time.NewTicker(2 * time.Minute) // Update prices + check resolutions (10 markets per cycle)
	eodTicker := time.NewTicker(1 * time.Minute)   // EOD reset check
	defer scanTicker.Stop()
	defer circuitTicker.Stop()
	defer reportTicker.Stop()
	defer priceTicker.Stop()
	defer eodTicker.Stop()

	// Initial scan
	scanWhales(ctx, whales, cc, client, sim, database, breaker, log, cfg.DryRun,
		&mu, prevSnapshots, &dailySpend, &tradesToday)

	for {
		select {
		case <-ctx.Done():
			return nil

		case <-scanTicker.C:
			if !breaker.IsAllowed() {
				log.Warn("circuit breaker open — skipping whale scan")
				continue
			}

			// Reload whales from DB (in case new ones were added)
			freshWhales, err := database.GetActiveWhaleWallets(ctx)
			if err == nil && len(freshWhales) > 0 {
				whales = freshWhales
			}

			scanWhales(ctx, whales, cc, client, sim, database, breaker, log, cfg.DryRun,
				&mu, prevSnapshots, &dailySpend, &tradesToday)

		case <-circuitTicker.C:
			if err := breaker.CheckDailyLoss(ctx); err != nil {
				log.Error("circuit check: %v", err)
			}

		case <-priceTicker.C:
			// Check for resolved markets (in background goroutine)
			if sim != nil {
				go func() {
					bgCtx, bgCancel := context.WithTimeout(context.Background(), 90*time.Second)
					defer bgCancel()
					sim.CheckMarketResolutions(bgCtx, "copy")
					sim.SaveSnapshot("copy")
				}()
			}

		case <-eodTicker.C:
			if sim != nil {
				sim.CheckEODReset()
			}

		case <-reportTicker.C:
			func() {
				mu.Lock()
				defer mu.Unlock()
				log.Info("📋 Copy report: %d trades today, $%.2f spent", tradesToday, dailySpend)
				if sim != nil {
					log.Info("%s", sim.Summary())
				}
			}()
		}
	}
}

func scanWhales(ctx context.Context, whales []db.WhaleWallet, cc *config.CopyConfig,
	client *polymarket.Client, sim *polymarket.SimEngine, database *db.DB,
	breaker *circuit.Breaker, log *logger.Logger, dryRun bool,
	mu *sync.Mutex, prevSnapshots map[string]*WhaleSnapshot,
	dailySpend *float64, tradesToday *int) {

	for _, whale := range whales {
		select {
		case <-ctx.Done():
			return
		default:
		}

		// Check daily spend
		overLimit := func() bool { mu.Lock(); defer mu.Unlock(); return *dailySpend >= cc.MaxDailySpend }()
		if overLimit {
			log.Debug("daily spend limit reached — skipping scans")
			return
		}

		// Fetch whale's current positions
		snapshot, err := fetchWhalePositions(ctx, whale.Address, log)
		if err != nil {
			log.Debug("fetch positions for %s: %v", whale.Address[:10], err)
			breaker.RecordError()
			continue
		}
		breaker.RecordSuccess()

		// Compare with previous snapshot
		mu.Lock()
		prev, hasPrev := prevSnapshots[whale.Address]
		prevSnapshots[whale.Address] = snapshot // Store AFTER reading prev
		mu.Unlock()

		if !hasPrev {
			log.Info("🐋 %s (%s): initial snapshot — %d positions", whale.Address[:10], whale.Label, len(snapshot.Positions))
			continue // First scan — just record, don't copy
		}

		// Detect changes (buys AND sells)
		newBuys, newSells := detectChanges(prev, snapshot)

		if len(newBuys) == 0 && len(newSells) == 0 {
			continue
		}

		if len(newBuys) > 0 {
			log.Info("🐋 %s (%s): %d new buys detected!", whale.Address[:10], whale.Label, len(newBuys))
		}
		if len(newSells) > 0 {
			log.Info("🐋 %s (%s): %d sells detected!", whale.Address[:10], whale.Label, len(newSells))
		}

		// Process sells first (exit before entering new positions)
		for _, sell := range newSells {
			if cc.MinDelayMs > 0 {
				time.Sleep(time.Duration(cc.MinDelayMs) * time.Millisecond)
			}

			var sellSize float64

			if sell.FullExit && dryRun && sim != nil {
				// Whale fully exited — sell ALL of our position
				ourPositions := sim.GetPositions()
				posKey := fmt.Sprintf("copy:%s:%s", sell.MarketSlug, sell.TokenID)
				if ourPos, have := ourPositions[posKey]; have {
					sellSize = ourPos.Size
					log.Info("🐋💨 %s FULL EXIT by %s — force-closing our entire position (%.0f shares)",
						sell.MarketSlug, whale.Label, sellSize)
				} else {
					log.Debug("[SIM] whale full exit %s but we have no position — skipping", sell.MarketSlug)
					continue
				}
			} else if cc.Proportional && sell.AvgPrice > 0.001 {
				// Proportional sell: X% of whale's sell size
				whaleSellValue := sell.Size * sell.AvgPrice
				ourSellValue := whaleSellValue * cc.CopyMultiplier
				if cc.MinCopyStake > 0 && ourSellValue < cc.MinCopyStake {
					ourSellValue = cc.MinCopyStake
				}
				if cc.MaxCopyPerTrade > 0 && ourSellValue > cc.MaxCopyPerTrade {
					ourSellValue = cc.MaxCopyPerTrade
				}
				sellSize = ourSellValue / sell.AvgPrice
			} else if cc.FixedStake > 0 {
				sellSize = cc.FixedStake / sell.AvgPrice
			} else {
				sellSize = sell.Size * whale.CopyMultiplier
				sellValue := sellSize * sell.AvgPrice
				if sellValue > whale.MaxCopyPerTrade {
					sellSize = whale.MaxCopyPerTrade / sell.AvgPrice
				}
			}

			if dryRun && sim != nil {
				t, err := sim.SimulateSell(ctx, "copy", sell.MarketSlug, sell.TokenID, sell.AvgPrice, sellSize)
				if err != nil {
					log.Debug("[SIM] copy sell skipped: %v", err)
					continue
				}
				if t != nil {
					pnl := safeFloat(t.PnL)
					func() { mu.Lock(); defer mu.Unlock(); *tradesToday++ }()
					if t.ID > 0 {
						_, _ = database.ExecContext(ctx, "UPDATE trades SET whale_address = $1 WHERE id = $2", whale.Address, t.ID)
					}

					log.Info("🐋→📉 SELL [SIM] %s sold by %s | selling %.0f shares @ $%.4f | PnL: $%.2f",
						sell.MarketSlug, whale.Label, sellSize, sell.AvgPrice, pnl)
				}
			}
		}

		// Then process buys
		for _, trade := range newBuys {

			// Apply delay
			if cc.MinDelayMs > 0 {
				time.Sleep(time.Duration(cc.MinDelayMs) * time.Millisecond)
			}

			// Calculate copy size
			var copyCost, copySize float64

			if cc.Proportional && trade.AvgPrice > 0.001 {
				// PROPORTIONAL MODE: copy X% of whale's trade size
				// This preserves the whale's confidence signal
				whaleTradeCost := trade.Size * trade.AvgPrice
				copyCost = whaleTradeCost * cc.CopyMultiplier // e.g. 0.01 = 1% of whale's trade

				// Apply floor (min stake)
				if cc.MinCopyStake > 0 && copyCost < cc.MinCopyStake {
					copyCost = cc.MinCopyStake
				}

				// Apply cap (max per trade)
				if cc.MaxCopyPerTrade > 0 && copyCost > cc.MaxCopyPerTrade {
					copyCost = cc.MaxCopyPerTrade
				}

				copySize = copyCost / trade.AvgPrice
				log.Debug("proportional: whale $%.2f × %.2f%% → our $%.2f (%.0f shares)",
					whaleTradeCost, cc.CopyMultiplier*100, copyCost, copySize)

			} else if cc.FixedStake > 0 && trade.AvgPrice > 0.001 {
				copyCost = cc.FixedStake
				copySize = copyCost / trade.AvgPrice
			} else if cc.FixedStake > 0 {
				continue // Skip: price too low or zero
			} else {
				copySize = trade.Size * whale.CopyMultiplier
				copyCost = copySize * trade.AvgPrice
				if copyCost > whale.MaxCopyPerTrade {
					copyCost = whale.MaxCopyPerTrade
					copySize = copyCost / trade.AvgPrice
				}
			}

			// Check daily limit
			overBudget := func() bool { mu.Lock(); defer mu.Unlock(); return *dailySpend+copyCost > cc.MaxDailySpend }()
			if overBudget {
				log.Warn("daily limit reached — skipping copy of %s", trade.MarketSlug)
				continue
			}

			if dryRun && sim != nil {
				t, err := sim.SimulateBuy(ctx, "copy", trade.MarketSlug, trade.TokenID, trade.AvgPrice, copySize)
				if err != nil {
					log.Warn("[SIM] copy buy failed: %v", err)
					continue
				}
				if t == nil {
					continue
				}

				func() { mu.Lock(); defer mu.Unlock(); *dailySpend += copyCost; *tradesToday++ }()

				_ = database.UpsertPosition(ctx, "copy", trade.MarketSlug, trade.TokenID, "YES", copySize, trade.AvgPrice)
				// Track which whale triggered this trade
				if t.ID > 0 {
					_, _ = database.ExecContext(ctx, "UPDATE trades SET whale_address = $1 WHERE id = $2", whale.Address, t.ID)
				}

				log.Info("🐋→📋 COPY [SIM] %s bought by %s | copying %.0f shares @ $%.4f ($%.2f)",
					trade.MarketSlug, whale.Label, copySize, trade.AvgPrice, copyCost)
			} else {
				log.Info("🐋→📋 COPY [LIVE] would copy %s — LIVE NOT IMPLEMENTED", trade.MarketSlug)
			}
		}
	}
}

func fetchWhalePositions(ctx context.Context, address string, log *logger.Logger) (*WhaleSnapshot, error) {
	// Use Polymarket Data API v1 for user positions
	url := fmt.Sprintf("https://data-api.polymarket.com/v1/positions?user=%s&sizeThreshold=0.1", address)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch positions: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("positions status %d: %s", resp.StatusCode, string(body))
	}

	var positions []DataAPIPosition
	if err := json.NewDecoder(resp.Body).Decode(&positions); err != nil {
		return &WhaleSnapshot{
			Address:   address,
			Positions: make(map[string]WhalePosition),
			FetchedAt: time.Now(),
		}, nil
	}

	snapshot := &WhaleSnapshot{
		Address:   address,
		Positions: make(map[string]WhalePosition),
		FetchedAt: time.Now(),
	}

	for _, p := range positions {
		key := p.ConditionID + ":" + p.Asset
		snapshot.Positions[key] = WhalePosition{
			MarketSlug: p.ConditionID, // Will use conditionID as identifier
			TokenID:    p.Asset,
			Size:       p.Size,
			AvgPrice:   p.AvgPrice,
		}
	}

	return snapshot, nil
}

func detectChanges(prev, current *WhaleSnapshot) (buys []WhalePosition, sells []WhalePosition) {
	// Detect buys: new positions or increased size
	for key, curPos := range current.Positions {
		prevPos, existed := prev.Positions[key]
		if !existed {
			buys = append(buys, curPos)
		} else if curPos.Size > prevPos.Size*1.05 { // 5% threshold to avoid noise
			delta := curPos.Size - prevPos.Size
			buys = append(buys, WhalePosition{
				MarketSlug: curPos.MarketSlug,
				TokenID:    curPos.TokenID,
				Size:       delta,
				AvgPrice:   curPos.AvgPrice,
			})
		}
	}

	// Detect sells: position decreased or disappeared
	for key, prevPos := range prev.Positions {
		curPos, exists := current.Positions[key]
		if !exists {
			// Position completely closed — whale fully exited
			sells = append(sells, WhalePosition{
				MarketSlug: prevPos.MarketSlug,
				TokenID:    prevPos.TokenID,
				Size:       prevPos.Size,
				AvgPrice:   prevPos.AvgPrice,
				FullExit:   true,
			})
		} else if curPos.Size < prevPos.Size*0.95 { // 5% threshold
			delta := prevPos.Size - curPos.Size
			sells = append(sells, WhalePosition{
				MarketSlug: prevPos.MarketSlug,
				TokenID:    prevPos.TokenID,
				Size:       delta,
				AvgPrice:   curPos.AvgPrice,
			})
		}
	}

	return
}

func safeFloat(f *float64) float64 {
	if f == nil {
		return 0
	}
	return *f
}
