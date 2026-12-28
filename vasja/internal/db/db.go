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
	for i, j := 0, len(candles)-1; i < j; i, j = i+1, j-1 {
		candles[i], candles[j] = candles[j], candles[i]
	}
	return candles, nil
}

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
}

func (d *DB) InsertTrade(ctx context.Context, t *Trade) error {
	meta, _ := json.Marshal(t.Metadata)
	return d.conn.QueryRowContext(ctx,
		`INSERT INTO trades (strategy, symbol, side, position_side, entry_price,
		  quantity, orig_quantity, sl_price, tp1_price, tp2_price, tp3_price,
		  status, order_id, metadata, opened_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		 RETURNING id`,
		t.Strategy, t.Symbol, t.Side, t.PositionSide, t.EntryPrice,
		t.Quantity, t.OrigQuantity, t.SLPrice, t.TP1Price, t.TP2Price, t.TP3Price,
		t.Status, t.OrderID, string(meta), t.OpenedAt).Scan(&t.ID)
}

func (d *DB) UpdateTradeTPStage(ctx context.Context, tradeID int64, stage int, newQty, newSL float64) error {
	_, err := d.conn.ExecContext(ctx,
		`UPDATE trades SET tp_stage=$1, quantity=$2, sl_price=$3, updated_at=NOW()
		 WHERE id=$4`, stage, newQty, newSL, tradeID)
	return err
}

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

func (d *DB) AppendOrderResult(ctx context.Context, tradeID int64, orderID, kind string, profit, commission float64, addToPnl bool) error {
	entry := []map[string]interface{}{
		{
			"orderId":    orderID,
			"kind":       kind,
			"profit":     profit,
			"commission": commission,
			"ts":         time.Now().UTC().Format(time.RFC3339),
		},
	}
	entryJSON, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	pnlDelta := 0.0
	if addToPnl {
		pnlDelta = profit + commission
	}
	_, err = d.conn.ExecContext(ctx,
		`UPDATE trades
		 SET pnl = COALESCE(pnl, 0) + $1,
		     metadata = jsonb_set(
		       jsonb_set(
		         COALESCE(metadata, '{}'::jsonb),
		         '{partial_orders}',
		         COALESCE(metadata->'partial_orders', '[]'::jsonb) || $2::jsonb,
		         true
		       ),
		       '{recompute_source}',
		       '"bot_authoritative"'::jsonb,
		       true
		     ),
		     updated_at = NOW()
		 WHERE id = $3`,
		pnlDelta, string(entryJSON), tradeID)

	_, _ = d.conn.ExecContext(ctx,
		`UPDATE trades SET metadata = jsonb_set(
		   metadata,
		   '{commission}',
		   (SELECT to_jsonb(COALESCE(SUM((e->>'commission')::float), 0))
		    FROM jsonb_array_elements(COALESCE(metadata->'partial_orders', '[]'::jsonb)) e)
		 ) WHERE id = $1`,
		tradeID)

	return err
}
func (d *DB) PromotePendingBreakout(ctx context.Context, positionSide string, entryPrice, quantity float64) (int64, error) {
	var id int64
	err := d.conn.QueryRowContext(ctx,
		`UPDATE trades
		 SET status = 'open',
		     entry_price = $1,
		     quantity = $2,
		     orig_quantity = $2,
		     metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
		       'promoted_at', to_char(NOW() AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"'),
		       'promoted_by', 'orphan_reconciler',
		       'recompute_source', 'bot_authoritative'
		     ),
		     updated_at = NOW()
		 WHERE id = (
		   SELECT id FROM trades
		   WHERE strategy = 'breakout'
		     AND position_side = $3
		     AND status = 'pending'
		   ORDER BY opened_at DESC
		   LIMIT 1
		 )
		 RETURNING id`,
		entryPrice, quantity, positionSide).Scan(&id)
	if err != nil {
		if err.Error() == "sql: no rows in result set" {
			return 0, nil
		}
		return 0, err
	}
	return id, nil
}

func (d *DB) ClosePendingBreakout(ctx context.Context, positionSide string, exitPrice, pnl float64) (int64, error) {
	var id int64
	err := d.conn.QueryRowContext(ctx,
		`UPDATE trades
		 SET status = 'closed',
		     exit_price = $1,
		     pnl = $2,
		     closed_at = NOW(),
		     metadata = COALESCE(metadata, '{}'::jsonb) || jsonb_build_object(
		       'closed_by', 'orphan_reconciler_pending_cleanup',
		       'closed_reason', 'breakout fired and position closed before reconciler could track',
		       'recompute_source', 'bot_authoritative'
		     ),
		     updated_at = NOW()
		 WHERE id = (
		   SELECT id FROM trades
		   WHERE strategy = 'breakout'
		     AND position_side = $1
		     AND status = 'pending'
		   ORDER BY opened_at DESC
		   LIMIT 1
		 )
		 RETURNING id`,
		exitPrice, pnl, positionSide).Scan(&id)
	if err != nil {
		if err.Error() == "sql: no rows in result set" {
			return 0, nil
		}
		return 0, err
	}
	return id, nil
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

type DailySession struct {
	Date       time.Time
	AsianHigh  float64
	AsianLow   float64
	RangePips  int
	BreakoutDir string
	Status     string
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

func (d *DB) SetTradePnL(ctx context.Context, tradeID int64, pnl float64) error {
	_, err := d.conn.ExecContext(ctx,
		`UPDATE trades SET pnl=$1, updated_at=NOW() WHERE id=$2`,
		pnl, tradeID)
	return err
}
