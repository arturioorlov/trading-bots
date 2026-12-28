package db

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"time"

	_ "github.com/lib/pq"

	"example.com/trading-bots/polymarket/internal/config"
	"example.com/trading-bots/polymarket/internal/logger"
)

// DB wraps sql.DB with convenience methods
type DB struct {
	*sql.DB
	log *logger.Logger
}

// New creates a new database connection
func New(cfg config.DatabaseConfig, log *logger.Logger) (*DB, error) {
	dsn := os.Getenv("POLY_DATABASE_DSN")
	if dsn == "" {
		return nil, fmt.Errorf("POLY_DATABASE_DSN is required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("ping db: %w", err)
	}

	log.Info("database connected: %s:%d/%s", cfg.Host, cfg.Port, cfg.DBName)

	return &DB{DB: db, log: log}, nil
}

// Trade represents a trade record
type Trade struct {
	ID           int64
	BotName      string
	MarketID     string
	TokenID      string
	Side         string
	Price        float64
	Size         float64
	Fee          float64
	OrderID      string
	Status       string
	PnL          *float64
	DryRun       bool
	CreatedAt    time.Time
	FilledAt     *time.Time
	WhaleAddress string
}

// InsertTrade records a new trade
func (db *DB) InsertTrade(ctx context.Context, t *Trade) (int64, error) {
	var id int64
	var err error
	if t.WhaleAddress != "" {
		err = db.QueryRowContext(ctx, `
			INSERT INTO trades (bot_name, market_id, token_id, side, price, size, fee, order_id, status, pnl, dry_run, whale_address)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
			RETURNING id`,
			t.BotName, t.MarketID, t.TokenID, t.Side, t.Price, t.Size, t.Fee, t.OrderID, t.Status, t.PnL, t.DryRun, t.WhaleAddress,
		).Scan(&id)
	} else {
		err = db.QueryRowContext(ctx, `
			INSERT INTO trades (bot_name, market_id, token_id, side, price, size, fee, order_id, status, pnl, dry_run)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			RETURNING id`,
			t.BotName, t.MarketID, t.TokenID, t.Side, t.Price, t.Size, t.Fee, t.OrderID, t.Status, t.PnL, t.DryRun,
		).Scan(&id)
	}

	if err != nil {
		return 0, fmt.Errorf("insert trade: %w", err)
	}
	return id, nil
}

// UpdateTradeStatus updates a trade's status and optionally PnL
func (db *DB) UpdateTradeStatus(ctx context.Context, id int64, status string, pnl *float64) error {
	var err error
	if pnl != nil {
		_, err = db.ExecContext(ctx, `
			UPDATE trades SET status = $1, pnl = $2, filled_at = NOW() WHERE id = $3`,
			status, *pnl, id)
	} else {
		_, err = db.ExecContext(ctx, `
			UPDATE trades SET status = $1 WHERE id = $2`, status, id)
	}
	return err
}

// UpsertPosition creates or updates a position
func (db *DB) UpsertPosition(ctx context.Context, botName, marketID, tokenID, side string, size, avgPrice float64) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO positions (bot_name, market_id, token_id, side, size, avg_price)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (bot_name, market_id, token_id, status)
		DO UPDATE SET size = positions.size + EXCLUDED.size,
		             avg_price = (positions.avg_price * positions.size + EXCLUDED.avg_price * EXCLUDED.size) / (positions.size + EXCLUDED.size)`,
		botName, marketID, tokenID, side, size, avgPrice)
	return err
}

// UpdateBotState updates bot status and metrics
func (db *DB) UpdateBotState(ctx context.Context, botName, status string, dailyPnl, totalPnl float64, tradesToday int) error {
	_, err := db.ExecContext(ctx, `
		UPDATE bot_state
		SET status = $1, daily_pnl = $2, total_pnl = $3, trades_today = $4, updated_at = NOW()
		WHERE bot_name = $5`,
		status, dailyPnl, totalPnl, tradesToday, botName)
	return err
}

// GetBotState returns current bot state
func (db *DB) GetBotState(ctx context.Context, botName string) (status string, dailyPnl, totalPnl float64, err error) {
	err = db.QueryRowContext(ctx, `
		SELECT status, daily_pnl, total_pnl FROM bot_state WHERE bot_name = $1`, botName,
	).Scan(&status, &dailyPnl, &totalPnl)
	return
}

// InsertCircuitEvent logs a circuit breaker event
func (db *DB) InsertCircuitEvent(ctx context.Context, botName, triggerType, triggerValue, action, notes string) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO circuit_events (bot_name, trigger_type, trigger_value, action_taken, notes)
		VALUES ($1, $2, $3, $4, $5)`,
		botName, triggerType, triggerValue, action, notes)
	return err
}

// UpsertMarket caches market metadata
func (db *DB) UpsertMarket(ctx context.Context, conditionID, slug, question, yesToken, noToken string,
	endDate time.Time, liquidity, volume float64, feeRateBps int, negRisk bool) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO markets (condition_id, slug, question, outcome_yes_token, outcome_no_token, end_date, liquidity, volume, fee_rate_bps, neg_risk, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NOW())
		ON CONFLICT (condition_id) DO UPDATE SET
			slug = EXCLUDED.slug, question = EXCLUDED.question,
			liquidity = EXCLUDED.liquidity, volume = EXCLUDED.volume,
			fee_rate_bps = EXCLUDED.fee_rate_bps, updated_at = NOW()`,
		conditionID, slug, question, yesToken, noToken, endDate, liquidity, volume, feeRateBps, negRisk)
	return err
}

// GetActiveWhaleWallets returns enabled whale wallets for copy trading
func (db *DB) GetActiveWhaleWallets(ctx context.Context) ([]WhaleWallet, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT address, label, copy_multiplier, max_copy_per_trade FROM whale_wallets WHERE active = true`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var wallets []WhaleWallet
	for rows.Next() {
		var w WhaleWallet
		if err := rows.Scan(&w.Address, &w.Label, &w.CopyMultiplier, &w.MaxCopyPerTrade); err != nil {
			return nil, err
		}
		wallets = append(wallets, w)
	}
	return wallets, rows.Err()
}

// WhaleWallet represents a tracked whale wallet
type WhaleWallet struct {
	Address         string
	Label           string
	CopyMultiplier  float64
	MaxCopyPerTrade float64
}

// UpdatePositionPrice updates current price and unrealized P&L for a position
func (db *DB) UpdatePositionPrice(ctx context.Context, botName, marketID, tokenID string, currentPrice, unrealizedPnL float64) error {
	_, err := db.ExecContext(ctx, `
		UPDATE positions SET current_price = $1, unrealized_pnl = $2
		WHERE bot_name = $3 AND market_id = $4 AND token_id = $5 AND status = 'open'`,
		currentPrice, unrealizedPnL, botName, marketID, tokenID)
	return err
}

// GetOpenPositionCount returns count of open positions for a bot
func (db *DB) GetOpenPositionCount(ctx context.Context, botName string) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM positions WHERE bot_name = $1 AND status = 'open'`, botName).Scan(&count)
	return count, err
}

// HasPosition checks if bot already has an open position in this market
func (db *DB) HasPosition(ctx context.Context, botName, marketID, tokenID string) (bool, error) {
	var count int
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM positions 
		WHERE bot_name = $1 AND market_id = $2 AND token_id = $3 AND status = 'open'`,
		botName, marketID, tokenID).Scan(&count)
	return count > 0, err
}

// SaveBalanceSnapshot records current bot balance for history tracking
func (db *DB) SaveBalanceSnapshot(ctx context.Context, botName string, balance, invested, realizedPnl, unrealizedPnl float64, openPositions, tradesCount int) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO balance_history (bot_name, balance, invested, realized_pnl, unrealized_pnl, open_positions, trades_count)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		botName, balance, invested, realizedPnl, unrealizedPnl, openPositions, tradesCount)
	return err
}

// GetBalanceHistory returns balance snapshots for a bot
func (db *DB) GetBalanceHistory(ctx context.Context, botName string, hours int) ([]BalanceSnapshot, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT balance, invested, realized_pnl, unrealized_pnl, open_positions, recorded_at
		FROM balance_history
		WHERE bot_name = $1 AND recorded_at >= NOW() - INTERVAL '1 hour' * $2
		ORDER BY recorded_at`, botName, hours)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var snapshots []BalanceSnapshot
	for rows.Next() {
		var s BalanceSnapshot
		rows.Scan(&s.Balance, &s.Invested, &s.RealizedPnL, &s.UnrealizedPnL, &s.OpenPositions, &s.RecordedAt)
		snapshots = append(snapshots, s)
	}
	return snapshots, rows.Err()
}

// BalanceSnapshot represents a point-in-time balance record
type BalanceSnapshot struct {
	Balance       float64
	Invested      float64
	RealizedPnL   float64
	UnrealizedPnL float64
	OpenPositions int
	RecordedAt    time.Time
}

// UpdateAllPositionPricesByBot updates current_price for all positions of a bot using stored token data
func (db *DB) UpdateAllPositionPricesByBot(ctx context.Context, botName string, priceMap map[string]float64) error {
	for tokenID, price := range priceMap {
		_, _ = db.ExecContext(ctx, `
			UPDATE positions SET current_price = $1, unrealized_pnl = ($1 - avg_price) * size
			WHERE bot_name = $2 AND token_id = $3 AND status = 'open'`,
			price, botName, tokenID)
	}
	return nil
}

// GetDailyPnL returns today's realized PnL for a bot
func (db *DB) GetDailyPnL(ctx context.Context, botName string) (float64, error) {
	var pnl sql.NullFloat64
	err := db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(pnl), 0) FROM trades
		WHERE bot_name = $1 AND created_at >= CURRENT_DATE AND pnl IS NOT NULL`, botName,
	).Scan(&pnl)
	if err != nil {
		return 0, err
	}
	return pnl.Float64, nil
}
