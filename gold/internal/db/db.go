package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	_ "github.com/lib/pq"
	"xauusd-bot/internal/config"
	"xauusd-bot/internal/logger"
)

type DB struct {
	conn *sql.DB
	log  *logger.Logger
}

func New(cfg config.DBConfig, log *logger.Logger) (*DB, error) {
	conn, err := sql.Open("postgres", cfg.DSN())
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	conn.SetMaxOpenConns(10)
	conn.SetMaxIdleConns(5)
	conn.SetConnMaxLifetime(5 * time.Minute)

	if err := conn.Ping(); err != nil {
		return nil, fmt.Errorf("ping db: %w", err)
	}
	log.Info("database connected")
	return &DB{conn: conn, log: log}, nil
}

func (d *DB) Close() { d.conn.Close() }
func (d *DB) Conn() *sql.DB { return d.conn }

func (d *DB) GetToken(ctx context.Context) (accessToken, refreshToken string, expiresAt time.Time, err error) {
	err = d.conn.QueryRowContext(ctx,
		"SELECT access_token, refresh_token, expires_at FROM saxo_token WHERE id=1").
		Scan(&accessToken, &refreshToken, &expiresAt)
	return
}

func (d *DB) SaveToken(ctx context.Context, accessToken, refreshToken string, expiresAt time.Time) error {
	_, err := d.conn.ExecContext(ctx, `
		INSERT INTO saxo_token (id, access_token, refresh_token, expires_at, updated_at)
		VALUES (1, $1, $2, $3, NOW())
		ON CONFLICT (id) DO UPDATE SET
			access_token = $1, refresh_token = $2, expires_at = $3, updated_at = NOW()`,
		accessToken, refreshToken, expiresAt)
	return err
}

func (d *DB) SaveTick(ctx context.Context, bid, ask, mid float64, tickTime time.Time) error {
	_, err := d.conn.ExecContext(ctx,
		"INSERT INTO ticks (bid, ask, mid, tick_time) VALUES ($1, $2, $3, $4)",
		bid, ask, mid, tickTime)
	return err
}

func (d *DB) UpsertCandle(ctx context.Context, tf string, candleTime time.Time, o, h, l, c float64, ticks int) error {
	_, err := d.conn.ExecContext(ctx, `
		INSERT INTO candles (timeframe, candle_time, open_price, high_price, low_price, close_price, tick_count)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (timeframe, candle_time) DO UPDATE SET
			high_price = GREATEST(candles.high_price, $4),
			low_price = LEAST(candles.low_price, $5),
			close_price = $6, tick_count = candles.tick_count + $7`,
		tf, candleTime, o, h, l, c, ticks)
	return err
}

func (d *DB) OpenTrade(ctx context.Context, strategy, direction string, entryPrice, amount, slPrice float64, saxoOrderID string) (int64, error) {
	var id int64
	err := d.conn.QueryRowContext(ctx, `
		INSERT INTO trades (strategy, direction, entry_price, amount, sl_price, saxo_order_id, status)
		VALUES ($1, $2, $3, $4, $5, $6, 'open') RETURNING id`,
		strategy, direction, entryPrice, amount, slPrice, saxoOrderID).Scan(&id)
	return id, err
}

func (d *DB) CloseTrade(ctx context.Context, id int64, exitPrice, pnl float64) error {
	_, err := d.conn.ExecContext(ctx, `
		UPDATE trades SET exit_price=$1, pnl=$2, status='closed', closed_at=NOW() WHERE id=$3`,
		exitPrice, pnl, id)
	return err
}

func (d *DB) GetOpenTrades(ctx context.Context) ([]Trade, error) {
	rows, err := d.conn.QueryContext(ctx,
		"SELECT id, strategy, direction, entry_price, amount, sl_price, saxo_position_id, sl_order_id FROM trades WHERE status='open'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var trades []Trade
	for rows.Next() {
		var t Trade
		if err := rows.Scan(&t.ID, &t.Strategy, &t.Direction, &t.EntryPrice, &t.Amount, &t.SLPrice, &t.SaxoPositionID, &t.SLOrderID); err != nil {
			return nil, err
		}
		trades = append(trades, t)
	}
	return trades, nil
}

func (d *DB) HasOpenXAUTrade(ctx context.Context) (bool, int64, error) {
	var id int64
	err := d.conn.QueryRowContext(ctx,
		"SELECT id FROM trades WHERE status='open' ORDER BY id LIMIT 1").Scan(&id)
	if err == sql.ErrNoRows {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, err
	}
	return true, id, nil
}

func (d *DB) SetTradeSLOrderID(ctx context.Context, tradeID int64, slOrderID string) error {
	_, err := d.conn.ExecContext(ctx,
		"UPDATE trades SET sl_order_id=$1 WHERE id=$2", slOrderID, tradeID)
	return err
}

func (d *DB) GetOpenSLOrderIDs(ctx context.Context) (map[string]int64, error) {
	rows, err := d.conn.QueryContext(ctx,
		"SELECT id, sl_order_id FROM trades WHERE status='open' AND sl_order_id IS NOT NULL AND sl_order_id <> ''")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int64)
	for rows.Next() {
		var id int64
		var slID string
		if err := rows.Scan(&id, &slID); err != nil {
			return nil, err
		}
		out[slID] = id
	}
	return out, nil
}

type Candle struct {
	O, H, L, C float64
}

func (d *DB) GetRecentCandles(ctx context.Context, tf string, limit int) ([]Candle, error) {
	rows, err := d.conn.QueryContext(ctx,
		"SELECT open_price, high_price, low_price, close_price FROM candles WHERE timeframe=$1 ORDER BY candle_time DESC LIMIT $2",
		tf, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candles []Candle
	for rows.Next() {
		var c Candle
		if err := rows.Scan(&c.O, &c.H, &c.L, &c.C); err != nil {
			return nil, err
		}
		candles = append(candles, c)
	}
	for i, j := 0, len(candles)-1; i < j; i, j = i+1, j-1 {
		candles[i], candles[j] = candles[j], candles[i]
	}
	return candles, nil
}

type TradeMetadata struct {
	EntryATR float64 `json:"entry_atr"`
	TPStage  int     `json:"tp_stage"`
}

func (d *DB) GetTradeMetadata(ctx context.Context, tradeID int64) (*TradeMetadata, error) {
	var raw []byte
	err := d.conn.QueryRowContext(ctx,
		"SELECT COALESCE(metadata, '{}') FROM trades WHERE id=$1", tradeID).Scan(&raw)
	if err != nil {
		return nil, err
	}
	var meta TradeMetadata
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &meta)
	}
	return &meta, nil
}

func (d *DB) SetTradeMetadata(ctx context.Context, tradeID int64, meta *TradeMetadata) error {
	data, _ := json.Marshal(meta)
	_, err := d.conn.ExecContext(ctx,
		"UPDATE trades SET metadata=$1 WHERE id=$2", data, tradeID)
	return err
}

func (d *DB) SetTradeTPStage(ctx context.Context, tradeID int64, stage int) error {
	meta, err := d.GetTradeMetadata(ctx, tradeID)
	if err != nil {
		meta = &TradeMetadata{}
	}
	meta.TPStage = stage
	return d.SetTradeMetadata(ctx, tradeID, meta)
}

func (d *DB) UpdateTradePositionID(ctx context.Context, tradeID int64, positionID string) error {
	_, err := d.conn.ExecContext(ctx,
		"UPDATE trades SET saxo_position_id=$1 WHERE id=$2", positionID, tradeID)
	return err
}

func (d *DB) SaveDailySession(ctx context.Context, tradeDate string, asianHigh, asianLow, asianRange float64, regime, htfTrend string) error {
	_, err := d.conn.ExecContext(ctx, `
		INSERT INTO daily_sessions (trade_date, asian_high, asian_low, asian_range, regime, htf_trend)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (trade_date) DO UPDATE SET
			asian_high=$2, asian_low=$3, asian_range=$4, regime=$5, htf_trend=$6`,
		tradeDate, asianHigh, asianLow, asianRange, regime, htfTrend)
	return err
}

func (d *DB) SetState(ctx context.Context, key, value string) error {
	_, err := d.conn.ExecContext(ctx, `
		INSERT INTO bot_state (key, value, updated_at) VALUES ($1, $2, NOW())
		ON CONFLICT (key) DO UPDATE SET value=$2, updated_at=NOW()`, key, value)
	return err
}

func (d *DB) GetState(ctx context.Context, key string) (string, error) {
	var val string
	err := d.conn.QueryRowContext(ctx, "SELECT value FROM bot_state WHERE key=$1", key).Scan(&val)
	return val, err
}

func (d *DB) GetDailyPnL(ctx context.Context, date string) (float64, error) {
	var pnl float64
	err := d.conn.QueryRowContext(ctx,
		"SELECT COALESCE(SUM(pnl), 0) FROM trades WHERE DATE(closed_at)=$1 AND status='closed'", date).Scan(&pnl)
	return pnl, err
}

type Trade struct {
	ID              int64
	Strategy        string
	Direction       string
	EntryPrice      float64
	Amount          float64
	SLPrice         *float64
	SaxoPositionID  *string
	SLOrderID       *string
}

func (d *DB) SetTradePnL(ctx context.Context, id int64, pnl float64) error {
	_, err := d.conn.ExecContext(ctx,
		`UPDATE trades SET pnl=$1 WHERE id=$2`, pnl, id)
	return err
}
