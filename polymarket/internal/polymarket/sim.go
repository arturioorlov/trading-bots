package polymarket

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"strconv"
	"sync"
	"time"

	"example.com/trading-bots/polymarket/internal/config"
	"example.com/trading-bots/polymarket/internal/db"
	"example.com/trading-bots/polymarket/internal/logger"
)

// SimEngine simulates order execution using real market data
// with realistic fill modeling including orderbook depth,
// adverse selection, and competition from other market makers
type SimEngine struct {
	mu          sync.Mutex
	balance     float64
	cfg         config.SimConfig
	client      *Client // Real client for market data
	db          *db.DB
	log         *logger.Logger
	positions   map[string]*SimPosition
	seenTrades  map[string]bool // dedup: marketID:tokenID:side → true
	totalOrders int
	totalFills  int
	dailySpend  float64
	dailyDate   string // YYYY-MM-DD for EOD reset
}

// SimPosition tracks a simulated position
type SimPosition struct {
	BotName       string
	MarketID      string
	TokenID       string
	Side          string
	Size          float64
	AvgPrice      float64
	CurrentPrice  float64
	UnrealizedPnL float64
	OpenedAt      time.Time
}

// NewSimEngine creates a simulation engine
// Tries to restore balance from last snapshot; falls back to config initial_balance
func NewSimEngine(cfg config.SimConfig, client *Client, database *db.DB, log *logger.Logger) *SimEngine {
	balance := cfg.InitialBalance

	// Balance is always calculated from InitialBalance - invested_in_positions
	// No need to restore from snapshot — positions are restored below
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	engine := &SimEngine{
		balance:    balance,
		cfg:        cfg,
		client:     client,
		db:         database,
		log:        log,
		positions:  make(map[string]*SimPosition),
		seenTrades: make(map[string]bool),
		dailyDate:  time.Now().UTC().Format("2006-01-02"),
	}

	// Restore open positions from DB so restarts don't lose state
	posRows, posErr := database.QueryContext(ctx,
		`SELECT bot_name, market_id, token_id, side, size, avg_price FROM positions WHERE status='open'`)
	if posErr == nil && posRows != nil {
		defer posRows.Close()
		restored := 0
		investedTotal := 0.0
		for posRows.Next() {
			var botName, marketID, tokenID, side string
			var size, avgPrice float64
			if posRows.Scan(&botName, &marketID, &tokenID, &side, &size, &avgPrice) == nil && size > 0 {
				key := fmt.Sprintf("%s:%s:%s", botName, marketID, tokenID)
				engine.positions[key] = &SimPosition{
					BotName:  botName,
					MarketID: marketID,
					TokenID:  tokenID,
					Side:     side,
					Size:     size,
					AvgPrice: avgPrice,
					OpenedAt: time.Now(),
				}
				investedTotal += avgPrice * size
				restored++
			}
		}
		if restored > 0 {
			// Total equity = cash + invested. Use initial_balance as the pool.
			// Cash = initial_balance - invested (what's left after positions)
			engine.balance = cfg.InitialBalance - investedTotal
			if engine.balance < 0 {
				engine.balance = 0
			}
			log.Info("📦 Restored %d positions (invested: $%.2f, cash: $%.2f, total: $%.2f)",
				restored, investedTotal, engine.balance, cfg.InitialBalance)
		}
	}

	return engine
}

// CheckEODReset resets daily counters at midnight UTC
func (s *SimEngine) CheckEODReset() {
	s.mu.Lock()
	defer s.mu.Unlock()

	today := time.Now().UTC().Format("2006-01-02")
	if today != s.dailyDate {
		s.log.Info("📅 EOD reset: new day %s (prev spend: $%.2f)", today, s.dailySpend)
		s.dailySpend = 0
		s.dailyDate = today
	}
}

// HasTraded checks if this exact trade was already executed (dedup)
func (s *SimEngine) HasTraded(botName, marketID, tokenID, side string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := botName + ":" + marketID + ":" + tokenID + ":" + side
	return s.seenTrades[key]
}

// MarkTraded records that a trade was executed
func (s *SimEngine) MarkTraded(botName, marketID, tokenID, side string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := botName + ":" + marketID + ":" + tokenID + ":" + side
	s.seenTrades[key] = true
}

// SimulateBuyWithOrderbook uses real orderbook data for realistic fill simulation
func (s *SimEngine) SimulateBuyWithOrderbook(ctx context.Context, botName, marketID, tokenID string,
	price, size float64, book *OrderBook) (*db.Trade, error) {

	// Calculate realistic fill probability based on orderbook
	fillProb := s.orderBookFillProbability(price, size, book, "BUY")

	if rand.Float64() > fillProb {
		s.mu.Lock()
		s.totalOrders++
		s.mu.Unlock()
		return nil, nil
	}

	// Use standard buy with adjusted probability
	trade, err := s.SimulateBuy(ctx, botName, marketID, tokenID, price, size)
	return trade, err
}

// orderBookFillProbability calculates fill probability from real orderbook
func (s *SimEngine) orderBookFillProbability(price, size float64, book *OrderBook, side string) float64 {
	if book == nil {
		return s.cfg.FillProbability
	}

	baseFill := s.cfg.FillProbability

	if side == "BUY" {
		// For buy: check if there are asks at or below our price
		totalAskLiquidity := 0.0
		for _, ask := range book.Asks {
			askPrice, _ := strconv.ParseFloat(ask.Price, 64)
			askSize, _ := strconv.ParseFloat(ask.Size, 64)
			if askPrice <= price {
				totalAskLiquidity += askSize
			}
		}
		// More liquidity at our price → higher fill probability
		if totalAskLiquidity >= size {
			baseFill = baseFill * 1.5 // Enough liquidity
		} else if totalAskLiquidity > 0 {
			baseFill = baseFill * (totalAskLiquidity / size) // Partial
		} else {
			baseFill = baseFill * 0.3 // No asks at our price
		}
	} else {
		// For sell: check if there are bids at or above our price
		totalBidLiquidity := 0.0
		for _, bid := range book.Bids {
			bidPrice, _ := strconv.ParseFloat(bid.Price, 64)
			bidSize, _ := strconv.ParseFloat(bid.Size, 64)
			if bidPrice >= price {
				totalBidLiquidity += bidSize
			}
		}
		if totalBidLiquidity >= size {
			baseFill = baseFill * 1.5
		} else if totalBidLiquidity > 0 {
			baseFill = baseFill * (totalBidLiquidity / size)
		} else {
			baseFill = baseFill * 0.2 // Very hard to sell
		}
	}

	if baseFill > 0.95 {
		baseFill = 0.95 // Never 100% certain
	}
	return baseFill
}

// UpdatePositionPrices fetches current prices and updates unrealized P&L
func (s *SimEngine) UpdatePositionPrices(ctx context.Context, botName string) {
	s.mu.Lock()
	positionsCopy := make(map[string]*SimPosition)
	for k, v := range s.positions {
		if v.BotName == botName || botName == "" {
			copy := *v
			positionsCopy[k] = &copy
		}
	}
	s.mu.Unlock()

	for key, pos := range positionsCopy {
		// Get current price from API
		currentPrice, err := s.client.GetPrice(ctx, pos.TokenID)
		if err != nil {
			continue
		}

		unrealizedPnL := (currentPrice - pos.AvgPrice) * pos.Size

		// Update in DB
		_ = s.db.UpdatePositionPrice(ctx, botName, pos.MarketID, pos.TokenID, currentPrice, unrealizedPnL)

		s.mu.Lock()
		if p, ok := s.positions[key]; ok {
			p.CurrentPrice = currentPrice
			p.UnrealizedPnL = unrealizedPnL
		}
		s.mu.Unlock()
	}
}

// CheckMarketResolutions checks if any markets have resolved and settles positions
// Reads from DB directly (not just in-memory) to catch all open positions
func (s *SimEngine) CheckMarketResolutions(ctx context.Context, botName string) {
	// Load open positions from DB — this catches positions that might not be in memory
	rows, err := s.db.QueryContext(ctx,
		"SELECT DISTINCT market_id FROM positions WHERE bot_name=$1 AND status='open' LIMIT 50", botName)
	if err != nil {
		s.log.Debug("check resolutions query: %v", err)
		return
	}
	defer rows.Close()

	var marketIDs []string
	for rows.Next() {
		var mid string
		if rows.Scan(&mid) == nil {
			marketIDs = append(marketIDs, mid)
		}
	}

	if len(marketIDs) == 0 {
		return
	}

	s.log.Info("🔍 Checking %d markets for resolutions...", len(marketIDs))

	resolved := 0
	checked := 0
	for _, marketID := range marketIDs {
		select {
		case <-ctx.Done():
			return
		default:
		}

		// Limit checks per cycle to avoid blocking the main loop
		if checked >= 10 {
			s.log.Info("🔍 Checked %d markets this cycle, %d resolved (continuing next cycle)", checked, resolved)
			break
		}

		// Check if market is closed via Gamma API (with timeout)
		checkCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		market, err := s.client.GetMarketByConditionID(checkCtx, marketID)
		cancel()
		if err != nil {
			continue
		}

		checked++

		if !market.Closed || !market.Resolved {
			// Only resolve when BOTH closed AND resolved
			// Closed but not resolved = trading halted, outcome not yet known
			continue
		}

		// Parse outcome prices from Gamma API to determine winner
		var outcomePrices []float64
		if market.OutcomePrices != "" {
			var priceStrings []interface{}
			if json.Unmarshal([]byte(market.OutcomePrices), &priceStrings) == nil {
				for _, ps := range priceStrings {
					switch v := ps.(type) {
					case string:
						if f, err := strconv.ParseFloat(v, 64); err == nil {
							outcomePrices = append(outcomePrices, f)
						}
					case float64:
						outcomePrices = append(outcomePrices, v)
					}
				}
			}
		}

		// Market is resolved — get all our positions in this market
		posRows, err := s.db.QueryContext(ctx,
			"SELECT token_id, size, avg_price FROM positions WHERE bot_name=$1 AND market_id=$2 AND status='open'",
			botName, marketID)
		if err != nil {
			continue
		}

		type posInfo struct {
			tokenID  string
			size     float64
			avgPrice float64
		}
		var positions []posInfo
		for posRows.Next() {
			var p posInfo
			if posRows.Scan(&p.tokenID, &p.size, &p.avgPrice) == nil {
				positions = append(positions, p)
			}
		}
		posRows.Close()

		for _, pos := range positions {
			// Determine settlement price from outcomePrices
			// ClobTokenIDs[0] = YES token, ClobTokenIDs[1] = NO token
			// OutcomePrices[0] = YES price, OutcomePrices[1] = NO price
			// After resolution: winner = 1.0, loser = 0.0
			settlementPrice := 0.0

			// Parse clobTokenIds to figure out which index our token is
			var tokenIDs []string
			if market.ClobTokenIDs != "" {
				json.Unmarshal([]byte(market.ClobTokenIDs), &tokenIDs)
			}

			tokenIndex := -1
			for i, tid := range tokenIDs {
				if tid == pos.tokenID {
					tokenIndex = i
					break
				}
			}

			if tokenIndex >= 0 && tokenIndex < len(outcomePrices) {
				settlementPrice = outcomePrices[tokenIndex]
			} else {
				// Fallback: try CLOB price API
				priceCtx, priceCancel := context.WithTimeout(ctx, 5*time.Second)
				p, err := s.client.GetPrice(priceCtx, pos.tokenID)
				priceCancel()
				if err == nil {
					settlementPrice = p
				}
				// If both fail, settlementPrice stays 0 (loss)
			}

			var pnl float64
			var status string

			if settlementPrice >= 0.95 {
				// Winner! Redeem at $1.00
				pnl = (1.0 - pos.avgPrice) * pos.size
				status = "redeemed"
				s.mu.Lock()
				s.balance += pos.size * 1.0
				s.mu.Unlock()
				s.log.Info("🎉 WINNER! %s → +$%.2f (%.0f shares @ $%.4f, settled $%.4f)", marketID[:16], pnl, pos.size, pos.avgPrice, settlementPrice)
			} else if settlementPrice > 0.05 {
				// Partial settlement
				pnl = (settlementPrice - pos.avgPrice) * pos.size
				s.mu.Lock()
				s.balance += pos.size * settlementPrice
				s.mu.Unlock()
				status = "settled"
				s.log.Info("📊 SETTLED: %s → $%.2f (%.0f shares @ $%.4f, settled $%.4f)", marketID[:16], pnl, pos.size, pos.avgPrice, settlementPrice)
			} else {
				// Total loss — outcome was NO (our YES = 0)
				pnl = -pos.avgPrice * pos.size
				status = "expired"
				s.log.Info("💀 LOSS: %s → -$%.2f (%.0f shares @ $%.4f)", marketID[:16], -pnl, pos.size, pos.avgPrice)
			}

			// Record in DB
			trade := &db.Trade{
				BotName:  botName,
				MarketID: marketID,
				TokenID:  pos.tokenID,
				Side:     "RESOLVE",
				Price:    settlementPrice,
				Size:     pos.size,
				PnL:      &pnl,
				Status:   status,
				DryRun:   true,
			}
			_, _ = s.db.InsertTrade(ctx, trade)

			// Remove from memory and DB
			key := fmt.Sprintf("%s:%s:%s", botName, marketID, pos.tokenID)
			s.mu.Lock()
			delete(s.positions, key)
			s.mu.Unlock()
			_, _ = s.db.ExecContext(ctx, "DELETE FROM positions WHERE bot_name=$1 AND market_id=$2 AND token_id=$3 AND status='open'",
				botName, marketID, pos.tokenID)
			resolved++
		}

		time.Sleep(100 * time.Millisecond) // Rate limit Gamma API
	}

	if resolved > 0 {
		s.log.Info("📊 Resolved %d positions this cycle", resolved)
	}
}

// Balance returns current simulated balance
func (s *SimEngine) Balance() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.balance
}

// SimulateBuy simulates buying shares using real market prices
func (s *SimEngine) SimulateBuy(ctx context.Context, botName, marketID, tokenID string, price, size float64) (*db.Trade, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// NaN/Inf guard
	if math.IsNaN(s.balance) || math.IsInf(s.balance, 0) {
		s.balance = s.cfg.InitialBalance
		s.log.Warn("🔧 Balance was NaN/Inf — reset to $%.2f", s.balance)
	}
	if math.IsNaN(price) || math.IsNaN(size) || price <= 0 || size <= 0 {
		return nil, fmt.Errorf("invalid price/size: price=%.4f size=%.4f", price, size)
	}

	cost := price * size

	// Check balance
	if cost > s.balance {
		return nil, fmt.Errorf("insufficient sim balance: need $%.2f, have $%.2f", cost, s.balance)
	}

	s.totalOrders++

	// === REALISTIC FILL SIMULATION ===

	// 1. Base fill probability from config
	fillProb := s.cfg.FillProbability

	// 2. Price-dependent fill: penny stocks fill less often (low liquidity)
	if price < 0.05 {
		fillProb *= 0.5 // Penny markets have thin books
	} else if price > 0.40 && price < 0.60 {
		fillProb *= 1.2 // Mid-range prices have best liquidity
		if fillProb > 1.0 {
			fillProb = 1.0
		}
	}

	// 3. Size-dependent fill: larger orders fill less often
	if size > 200 {
		fillProb *= 0.7
	} else if size > 500 {
		fillProb *= 0.4
	}

	// 4. Random fill check
	if rand.Float64() > fillProb {
		return nil, nil
	}

	// 5. Partial fill simulation — in reality you rarely get full fill
	fillRatio := 0.3 + rand.Float64()*0.7 // Fill 30-100% of order
	actualSize := size * fillRatio

	// 6. Slippage + adverse selection
	// When your bid gets filled, price often moves against you
	// because informed traders sell into your bid
	adverseSelection := 1.0 + (rand.Float64() * 0.008) // 0-0.8% adverse move
	slippage := 1.0 + float64(s.cfg.SlippageBps)/10000.0
	executedPrice := price * slippage * adverseSelection
	size = actualSize // Use partial fill
	actualCost := executedPrice * size

	if actualCost > s.balance {
		return nil, fmt.Errorf("insufficient sim balance after slippage: need $%.2f, have $%.2f", actualCost, s.balance)
	}

	s.balance -= actualCost

	// Track position
	key := fmt.Sprintf("%s:%s:%s", botName, marketID, tokenID)
	if pos, ok := s.positions[key]; ok {
		// Average in
		totalSize := pos.Size + size
		pos.AvgPrice = (pos.AvgPrice*pos.Size + executedPrice*size) / totalSize
		pos.Size = totalSize
	} else {
		s.positions[key] = &SimPosition{
			BotName:  botName,
			MarketID: marketID,
			TokenID:  tokenID,
			Side:     "YES", // derive from context
			Size:     size,
			AvgPrice: executedPrice,
			OpenedAt: time.Now(),
		}
	}

	// Record in DB
	trade := &db.Trade{
		BotName:  botName,
		MarketID: marketID,
		TokenID:  tokenID,
		Side:     "BUY",
		Price:    executedPrice,
		Size:     size,
		Status:   "filled",
		DryRun:   true,
	}

	id, err := s.db.InsertTrade(ctx, trade)
	if err != nil {
		return nil, fmt.Errorf("sim record trade: %w", err)
	}
	trade.ID = id

	s.totalFills++
	s.log.Info("[SIM] BUY %.0f shares @ $%.4f = $%.2f | balance: $%.2f (fill rate: %d/%d = %.0f%%)",
		size, executedPrice, actualCost, s.balance, s.totalFills, s.totalOrders,
		float64(s.totalFills)/float64(s.totalOrders)*100)

	return trade, nil
}

// SimulateSell simulates selling shares
func (s *SimEngine) SimulateSell(ctx context.Context, botName, marketID, tokenID string, price, size float64) (*db.Trade, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := fmt.Sprintf("%s:%s:%s", botName, marketID, tokenID)
	pos, ok := s.positions[key]
	if !ok || pos.Size < size {
		available := 0.0
		if ok {
			available = pos.Size
		}
		return nil, fmt.Errorf("insufficient sim position: want %.0f, have %.0f", size, available)
	}

	// === REALISTIC SELL SIMULATION ===

	// Fill probability for sells — harder to sell illiquid positions
	fillProb := s.cfg.FillProbability
	if price < 0.05 {
		fillProb *= 0.3 // Very hard to sell penny positions
	}
	if size > 200 {
		fillProb *= 0.6
	}
	if rand.Float64() > fillProb {
		return nil, fmt.Errorf("sell order not filled (low liquidity)")
	}

	// Partial fills on sells too
	fillRatio := 0.4 + rand.Float64()*0.6 // 40-100%
	actualSize := size
	if actualSize > pos.Size {
		actualSize = pos.Size
	}
	actualSize *= fillRatio
	if actualSize < 1 {
		actualSize = 1
	}
	size = actualSize

	// Slippage + adverse selection on sells
	adverseSelection := 1.0 - (rand.Float64() * 0.006) // 0-0.6% adverse
	slippage := 1.0 - float64(s.cfg.SlippageBps)/10000.0
	executedPrice := price * slippage * adverseSelection
	proceeds := executedPrice * size

	// Calculate PnL
	pnl := (executedPrice - pos.AvgPrice) * size

	s.balance += proceeds
	pos.Size -= size

	if pos.Size <= 0 {
		delete(s.positions, key)
		// Update DB: mark position as closed
		_, _ = s.db.ExecContext(ctx,
			"UPDATE positions SET status='closed', closed_at=NOW() WHERE bot_name=$1 AND market_id=$2 AND token_id=$3 AND status='open'",
			botName, marketID, tokenID)
	} else {
		// Update DB: reduce position size
		_, _ = s.db.ExecContext(ctx,
			"UPDATE positions SET size=$1 WHERE bot_name=$2 AND market_id=$3 AND token_id=$4 AND status='open'",
			pos.Size, botName, marketID, tokenID)
	}

	trade := &db.Trade{
		BotName:  botName,
		MarketID: marketID,
		TokenID:  tokenID,
		Side:     "SELL",
		Price:    executedPrice,
		Size:     size,
		PnL:      &pnl,
		Status:   "filled",
		DryRun:   true,
	}

	id, err := s.db.InsertTrade(ctx, trade)
	if err != nil {
		return nil, fmt.Errorf("sim record trade: %w", err)
	}
	trade.ID = id

	s.log.Info("[SIM] SELL %.0f shares @ $%.4f = $%.2f | PnL: $%.2f | balance: $%.2f",
		size, executedPrice, proceeds, pnl, s.balance)

	return trade, nil
}

// SimulateRedeem simulates redeeming a winning position
func (s *SimEngine) SimulateRedeem(ctx context.Context, botName, marketID, tokenID string, size float64) (*db.Trade, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := fmt.Sprintf("%s:%s:%s", botName, marketID, tokenID)
	pos, ok := s.positions[key]
	if !ok {
		return nil, fmt.Errorf("no sim position to redeem: %s", key)
	}

	// Redeem at $1.00 (winning outcome)
	proceeds := size * 1.0
	pnl := (1.0 - pos.AvgPrice) * size

	s.balance += proceeds
	pos.Size -= size

	if pos.Size <= 0 {
		delete(s.positions, key)
	}

	trade := &db.Trade{
		BotName:  botName,
		MarketID: marketID,
		TokenID:  tokenID,
		Side:     "REDEEM",
		Price:    1.0,
		Size:     size,
		PnL:      &pnl,
		Status:   "redeemed",
		DryRun:   true,
	}

	id, err := s.db.InsertTrade(ctx, trade)
	if err != nil {
		return nil, fmt.Errorf("sim record redeem: %w", err)
	}
	trade.ID = id

	s.log.Info("[SIM] REDEEM %.0f shares @ $1.00 | PnL: $%.2f | balance: $%.2f",
		size, pnl, s.balance)

	return trade, nil
}

// GetPositions returns all open simulated positions
func (s *SimEngine) GetPositions() map[string]*SimPosition {
	s.mu.Lock()
	defer s.mu.Unlock()

	result := make(map[string]*SimPosition, len(s.positions))
	for k, v := range s.positions {
		copy := *v
		result[k] = &copy
	}
	return result
}

// Summary returns a text summary of the simulation state
func (s *SimEngine) Summary() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	fillRate := 0.0
	if s.totalOrders > 0 {
		fillRate = float64(s.totalFills) / float64(s.totalOrders) * 100
	}

	// Calculate total equity = cash + value of all positions
	invested := 0.0
	unrealizedPnL := 0.0
	for _, pos := range s.positions {
		invested += pos.AvgPrice * pos.Size
		unrealizedPnL += pos.UnrealizedPnL
	}
	totalEquity := s.balance + invested + unrealizedPnL
	totalPnL := totalEquity - s.cfg.InitialBalance

	return fmt.Sprintf("💰 Cash: $%.2f | Invested: $%.2f | Equity: $%.2f | P&L: %+.2f | Positions: %d | Fill Rate: %.0f%% (%d/%d)",
		s.balance, invested, totalEquity, totalPnL, len(s.positions), fillRate, s.totalFills, s.totalOrders)
}

// SaveSnapshot saves current balance state to DB for history tracking
func (s *SimEngine) SaveSnapshot(botName string) {
	s.mu.Lock()
	invested := 0.0
	unrealizedPnl := 0.0
	for _, pos := range s.positions {
		invested += pos.AvgPrice * pos.Size
		unrealizedPnl += pos.UnrealizedPnL
	}
	balance := s.balance
	posCount := len(s.positions)
	fills := s.totalFills
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = s.db.SaveBalanceSnapshot(ctx, botName, balance, invested, 0, unrealizedPnl, posCount, fills)
}
