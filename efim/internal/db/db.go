package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "github.com/lib/pq"
)

type DB struct {
	conn *sql.DB
}

func New(dsn string) (*DB, error) {
	conn, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("db open: %w", err)
	}
	conn.SetMaxOpenConns(10)
	conn.SetMaxIdleConns(5)
	conn.SetConnMaxLifetime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := conn.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("db ping: %w", err)
	}
	return &DB{conn: conn}, nil
}

func (d *DB) Close() error {
	return d.conn.Close()
}

func (d *DB) Conn() *sql.DB {
	return d.conn
}

// --- Ticks ---

type Tick struct {
	TS  time.Time
	Bid float64
	Ask float64
	Mid float64
}

func (d *DB) InsertTick(ctx context.Context, t Tick) error {
	_, err := d.conn.ExecContext(ctx,
		`INSERT INTO ticks (ts, bid, ask, mid) VALUES ($1, $2, $3, $4)`,
		t.TS, t.Bid, t.Ask, t.Mid)
	return err
}

// --- Candles ---

type Candle struct {
	TS        time.Time
	Open      float64
	High      float64
	Low       float64
	Close     float64
	TickCount int
}

func (d *DB) UpsertCandle(ctx context.Context, c Candle) error {
	_, err := d.conn.ExecContext(ctx,
		`INSERT INTO candles (ts, open, high, low, close, tick_count)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (ts) DO UPDATE SET
		   high = GREATEST(candles.high, EXCLUDED.high),
		   low = LEAST(candles.low, EXCLUDED.low),
		   close = EXCLUDED.close,
		   tick_count = EXCLUDED.tick_count`,
		c.TS, c.Open, c.High, c.Low, c.Close, c.TickCount)
	return err
}

func (d *DB) GetRecentCandles(ctx context.Context, limit int) ([]Candle, error) {
	rows, err := d.conn.QueryContext(ctx,
		`SELECT ts, open, high, low, close, tick_count
		 FROM candles ORDER BY ts DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var candles []Candle
	for rows.Next() {
		var c Candle
		if err := rows.Scan(&c.TS, &c.Open, &c.High, &c.Low, &c.Close, &c.TickCount); err != nil {
			return nil, err
		}
		candles = append(candles, c)
	}
	// Reverse to chronological order
	for i, j := 0, len(candles)-1; i < j; i, j = i+1, j-1 {
		candles[i], candles[j] = candles[j], candles[i]
	}
	return candles, nil
}

// --- Trades ---

type Trade struct {
	ID           int64
	Strategy     string
	Symbol       string
	Side         string
	PositionSide string
	EntryPrice   float64
	ExitPrice    float64
	Quantity     float64
	OrigQuantity float64
	SLPrice      float64
	TP1Price     float64
	TP2Price     float64
	TP3Price     float64
	TPStage      int
	PnL          float64
	Status       string
	OrderID      string
	Metadata     map[string]interface{}
	OpenedAt     time.Time
	ClosedAt     *time.Time

	EntryOIDeltaPct  *float64 // OI Δ% over momentum window at entry
	EntryVolumeRatio *float64 // current vol / SMA at entry
	EntryMomentumPct *float64 // 24h price Δ% at entry
	RiskPctUsed      *float64 // risk_pct chosen by ladder when entering
	PnLRealizedBingX *float64 // exact realized PnL+commission from BingX income endpoint
	ClosedReason     *string  // sl|tp1|tp2|tp3|trail|timeout|manual|reconciler
}

func (d *DB) InsertTrade(ctx context.Context, t *Trade) error {
	meta, _ := json.Marshal(t.Metadata)
	return d.conn.QueryRowContext(ctx,
		`INSERT INTO trades (strategy, symbol, side, position_side, entry_price,
		  quantity, orig_quantity, sl_price, tp1_price, tp2_price, tp3_price,
		  status, order_id, metadata, opened_at,
		  entry_oi_delta_pct, entry_volume_ratio, entry_momentum_pct,
		  risk_pct_used)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,
		         $16,$17,$18,$19)
		 RETURNING id`,
		t.Strategy, t.Symbol, t.Side, t.PositionSide, t.EntryPrice,
		t.Quantity, t.OrigQuantity, t.SLPrice, t.TP1Price, t.TP2Price, t.TP3Price,
		t.Status, t.OrderID, string(meta), t.OpenedAt,
		t.EntryOIDeltaPct, t.EntryVolumeRatio, t.EntryMomentumPct,
		t.RiskPctUsed).Scan(&t.ID)
}

// MarkTradeClosed closes a trade with full SHARK context: pnl from local
// computation, optional bingx-reported pnl, and a structured close reason.
// Use this for SHARK-strategy exits; the legacy CloseTrade is kept for
// backward compatibility with the old breakout/scalper code.
func (d *DB) MarkTradeClosed(ctx context.Context, tradeID int64, reason string,
	exitPrice float64, pnlLocal float64, pnlBingX *float64) error {
	_, err := d.conn.ExecContext(ctx, `
		UPDATE trades
		SET status='closed',
		    exit_price=$2,
		    pnl=$3,
		    pnl_realized_bingx=$4,
		    closed_reason=$5,
		    closed_at=NOW(),
		    updated_at=NOW()
		WHERE id=$1
	`, tradeID, exitPrice, pnlLocal, pnlBingX, reason)
	return err
}

// GetTradeByID returns a single trade row including SHARK context fields.
// Returns sql.ErrNoRows if not found.
func (d *DB) GetTradeByID(ctx context.Context, id int64) (Trade, error) {
	var t Trade
	var meta sql.NullString
	var orderID sql.NullString
	var symbol sql.NullString
	var entryPrice, exitPrice, slPrice, tp1Price, tp2Price, tp3Price, pnl sql.NullFloat64
	var status sql.NullString
	var closedAt sql.NullTime
	var entryOI, entryVol, entryMom, riskPct, pnlBingX sql.NullFloat64
	var closedReason sql.NullString
	err := d.conn.QueryRowContext(ctx, `
		SELECT id, strategy, symbol, side, position_side, entry_price, exit_price,
		       quantity, orig_quantity, sl_price, tp1_price, tp2_price, tp3_price,
		       tp_stage, pnl, status, order_id, metadata, opened_at, closed_at,
		       entry_oi_delta_pct, entry_volume_ratio, entry_momentum_pct,
		       risk_pct_used, pnl_realized_bingx, closed_reason
		FROM trades WHERE id=$1
	`, id).Scan(&t.ID, &t.Strategy, &symbol, &t.Side, &t.PositionSide,
		&entryPrice, &exitPrice, &t.Quantity, &t.OrigQuantity,
		&slPrice, &tp1Price, &tp2Price, &tp3Price, &t.TPStage, &pnl,
		&status, &orderID, &meta, &t.OpenedAt, &closedAt,
		&entryOI, &entryVol, &entryMom, &riskPct, &pnlBingX, &closedReason)
	if err != nil {
		return t, err
	}
	if symbol.Valid {
		t.Symbol = symbol.String
	}
	if entryPrice.Valid {
		t.EntryPrice = entryPrice.Float64
	}
	if exitPrice.Valid {
		t.ExitPrice = exitPrice.Float64
	}
	if slPrice.Valid {
		t.SLPrice = slPrice.Float64
	}
	if tp1Price.Valid {
		t.TP1Price = tp1Price.Float64
	}
	if tp2Price.Valid {
		t.TP2Price = tp2Price.Float64
	}
	if tp3Price.Valid {
		t.TP3Price = tp3Price.Float64
	}
	if pnl.Valid {
		t.PnL = pnl.Float64
	}
	if status.Valid {
		t.Status = status.String
	}
	if orderID.Valid {
		t.OrderID = orderID.String
	}
	if meta.Valid {
		_ = json.Unmarshal([]byte(meta.String), &t.Metadata)
	}
	if closedAt.Valid {
		ca := closedAt.Time
		t.ClosedAt = &ca
	}
	if entryOI.Valid {
		v := entryOI.Float64
		t.EntryOIDeltaPct = &v
	}
	if entryVol.Valid {
		v := entryVol.Float64
		t.EntryVolumeRatio = &v
	}
	if entryMom.Valid {
		v := entryMom.Float64
		t.EntryMomentumPct = &v
	}
	if riskPct.Valid {
		v := riskPct.Float64
		t.RiskPctUsed = &v
	}
	if pnlBingX.Valid {
		v := pnlBingX.Float64
		t.PnLRealizedBingX = &v
	}
	if closedReason.Valid {
		v := closedReason.String
		t.ClosedReason = &v
	}
	return t, nil
}

func (d *DB) UpdateTradeTPStage(ctx context.Context, tradeID int64, stage int, newQty, newSL float64) error {
	_, err := d.conn.ExecContext(ctx,
		`UPDATE trades SET tp_stage=$1, quantity=$2, sl_price=$3, updated_at=NOW()
		 WHERE id=$4`, stage, newQty, newSL, tradeID)
	return err
}

// AddPartialPnL adds realized PnL from a partial close to the trade's running total.
func (d *DB) AddPartialPnL(ctx context.Context, tradeID int64, partialPnL float64) error {
	_, err := d.conn.ExecContext(ctx,
		`UPDATE trades SET pnl = COALESCE(pnl, 0) + $1, updated_at=NOW()
		 WHERE id=$2`, partialPnL, tradeID)
	return err
}

func (d *DB) CloseTrade(ctx context.Context, tradeID int64, exitPrice, pnl float64) error {
	_, err := d.conn.ExecContext(ctx,
		`UPDATE trades SET status='closed', exit_price=$1,
		  pnl = COALESCE(pnl, 0) + $2,
		  closed_at=NOW(), updated_at=NOW() WHERE id=$3`,
		exitPrice, pnl, tradeID)
	return err
}

// CountLastNClosedLosses returns the consecutive SL-streak count of the most
// recent closed trades, plus the closed_at of the newest closed row.
//

//   - Walk closed trades in reverse chronological order, up to N rows.
//   - Increment the streak ONLY when closed_reason='sl' (explicit stop-loss hit).
//   - Stop on the first row whose closed_reason is NOT 'sl' (e.g. tp1/tp2/tp3,
//     trailing, be, timeout, manual).
//   - Stop on the first row whose closed_reason IS NULL — those are pre-SHARK
//     legacy trades (XAUT scalper/breakout) that did not record a reason and
//     must NOT contribute to the SHARK streak.
//
// Used by the consecutive-loss circuit breaker in main.go to pause scalper
// entries after a streak of losing trades within a cooldown window.
func (d *DB) CountLastNClosedLosses(ctx context.Context, n int) (lossesInStreak int, lastCloseAt time.Time, err error) {
	rows, qerr := d.conn.QueryContext(ctx,
		`SELECT closed_reason, closed_at FROM trades
		 WHERE status='closed' AND closed_at IS NOT NULL
		 ORDER BY closed_at DESC
		 LIMIT $1`, n)
	if qerr != nil {
		return 0, time.Time{}, qerr
	}
	defer rows.Close()
	count := 0
	first := true
	stopped := false
	for rows.Next() {
		var reason sql.NullString
		var closedAt time.Time
		if serr := rows.Scan(&reason, &closedAt); serr != nil {
			return 0, time.Time{}, serr
		}
		if first {
			lastCloseAt = closedAt
			first = false
		}
		if stopped {
			continue
		}
		if reason.Valid && reason.String == "sl" {
			count++
			continue
		}
		// Non-SL reason OR NULL (legacy pre-SHARK trade) breaks the streak.
		stopped = true
	}
	return count, lastCloseAt, rows.Err()
}

func (d *DB) GetOpenTrades(ctx context.Context) ([]Trade, error) {
	rows, err := d.conn.QueryContext(ctx,
		`SELECT id, strategy, symbol, side, position_side, entry_price,
		  quantity, orig_quantity, sl_price, tp1_price, tp2_price, tp3_price,
		  tp_stage, status, order_id, metadata, opened_at
		 FROM trades WHERE status='open' ORDER BY opened_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var trades []Trade
	for rows.Next() {
		var t Trade
		var meta string
		if err := rows.Scan(&t.ID, &t.Strategy, &t.Symbol, &t.Side, &t.PositionSide,
			&t.EntryPrice, &t.Quantity, &t.OrigQuantity, &t.SLPrice,
			&t.TP1Price, &t.TP2Price, &t.TP3Price, &t.TPStage,
			&t.Status, &t.OrderID, &meta, &t.OpenedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(meta), &t.Metadata)
		trades = append(trades, t)
	}
	return trades, nil
}

func (d *DB) CountTodayTrades(ctx context.Context, strategy string) (int, error) {
	var count int
	err := d.conn.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM trades
		 WHERE strategy=$1 AND opened_at >= CURRENT_DATE`,
		strategy).Scan(&count)
	return count, err
}

// --- Bot State ---

func (d *DB) SetState(ctx context.Context, key, value string) error {
	_, err := d.conn.ExecContext(ctx,
		`INSERT INTO bot_state (key, value, updated_at) VALUES ($1, $2, NOW())
		 ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=NOW()`,
		key, value)
	return err
}

func (d *DB) GetState(ctx context.Context, key string) (string, error) {
	var value string
	err := d.conn.QueryRowContext(ctx,
		`SELECT value FROM bot_state WHERE key=$1`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return value, err
}

// UpsertPerformanceLog writes (or updates) a daily summary row to
// performance_log. Called by the scanner's daily-summary loop at 00:00 UTC
// so the dashboard has a per-day series of realized PnL, trade count and
// win-rate without having to aggregate trades on the fly.
func (d *DB) UpsertPerformanceLog(ctx context.Context, date time.Time, startingBalance, endingBalance, realizedPnL float64, tradeCount, winCount, lossCount int) error {
	_, err := d.conn.ExecContext(ctx,
		`INSERT INTO performance_log
		   (date, starting_balance, ending_balance, realized_pnl, trade_count, win_count, loss_count, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		 ON CONFLICT (date) DO UPDATE SET
		   starting_balance = EXCLUDED.starting_balance,
		   ending_balance   = EXCLUDED.ending_balance,
		   realized_pnl     = EXCLUDED.realized_pnl,
		   trade_count      = EXCLUDED.trade_count,
		   win_count        = EXCLUDED.win_count,
		   loss_count       = EXCLUDED.loss_count,
		   created_at       = NOW()`,
		date, startingBalance, endingBalance, realizedPnL, tradeCount, winCount, lossCount)
	return err
}

// --- Daily Sessions ---

type DailySession struct {
	Date        time.Time
	AsianHigh   float64
	AsianLow    float64
	RangePips   int
	BreakoutDir string
	Status      string
}

func (d *DB) UpsertDailySession(ctx context.Context, s DailySession) error {
	_, err := d.conn.ExecContext(ctx,
		`INSERT INTO daily_sessions (date, asian_high, asian_low, range_pips, status)
		 VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (date) DO UPDATE SET
		   asian_high = GREATEST(daily_sessions.asian_high, EXCLUDED.asian_high),
		   asian_low = LEAST(daily_sessions.asian_low, EXCLUDED.asian_low),
		   range_pips = EXCLUDED.range_pips,
		   status = EXCLUDED.status,
		   updated_at = NOW()`,
		s.Date, s.AsianHigh, s.AsianLow, s.RangePips, s.Status)
	return err
}

func (d *DB) GetTodaySession(ctx context.Context) (*DailySession, error) {
	var s DailySession
	err := d.conn.QueryRowContext(ctx,
		`SELECT date, asian_high, asian_low, COALESCE(range_pips, 0),
		  COALESCE(breakout_dir, ''), status
		 FROM daily_sessions WHERE date = CURRENT_DATE`).
		Scan(&s.Date, &s.AsianHigh, &s.AsianLow, &s.RangePips, &s.BreakoutDir, &s.Status)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// --- API Config ---

type APIConfig struct {
	Env       string
	APIKey    string
	SecretKey string
}

func (d *DB) GetAPIConfig(ctx context.Context, env string) (*APIConfig, error) {
	var cfg APIConfig
	err := d.conn.QueryRowContext(ctx,
		`SELECT env, api_key, secret_key FROM api_config WHERE env=$1 ORDER BY id DESC LIMIT 1`,
		env).Scan(&cfg.Env, &cfg.APIKey, &cfg.SecretKey)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (d *DB) SaveAPIConfig(ctx context.Context, cfg APIConfig) error {
	_, err := d.conn.ExecContext(ctx,
		`INSERT INTO api_config (env, api_key, secret_key)
		 VALUES ($1, $2, $3)
		 ON CONFLICT DO NOTHING`,
		cfg.Env, cfg.APIKey, cfg.SecretKey)
	return err
}

// SetTradePnL replaces the pnl field with an exact value (not additive).
// Used by the BingX reconciler to overwrite the locally-computed (mid-price)
// estimate with the real profit+commission from the exchange.
func (d *DB) SetTradePnL(ctx context.Context, tradeID int64, pnl float64) error {
	_, err := d.conn.ExecContext(ctx,
		`UPDATE trades SET pnl=$1, updated_at=NOW() WHERE id=$2`,
		pnl, tradeID)
	return err
}
