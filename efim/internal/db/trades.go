package db

import (
	"context"
	"encoding/json"
	"time"
)

// HasRecentTradeWithin returns true if there exists ANY trade row for the
// symbol whose opened_at falls within the past `window`. It checks both
// open and closed trades — the SHARK scanner uses this to enforce the
// "recently_traded" cooldown so the bot doesn't re-enter the same symbol
// shortly after a partial fill, SL hit, or earlier momentum signal.
//
// Window <= 0 returns (false, nil) — a no-op that the caller can treat as
// "cooldown disabled".
func (d *DB) HasRecentTradeWithin(ctx context.Context, symbol string, window time.Duration) (bool, error) {
	if window <= 0 {
		return false, nil
	}
	cutoff := time.Now().UTC().Add(-window)
	var exists bool
	err := d.conn.QueryRowContext(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM trades
			WHERE symbol = $1 AND opened_at >= $2
		)
	`, symbol, cutoff).Scan(&exists)
	return exists, err
}

// TradesClosedYesterday returns all trades whose status is 'closed' and
// whose closed_at falls within yesterday's UTC day boundary
// [yesterday_00:00, today_00:00). Used by the daily-summary cron to compute
// win-rate and trade count for the previous day.
//
// Note: status comparison is case-sensitive against lowercase 'closed', the
// canonical SHARK rebuild value (see MarkTradeClosed).
func (d *DB) TradesClosedYesterday(ctx context.Context) ([]Trade, error) {
	now := time.Now().UTC()
	yEnd := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	yStart := yEnd.Add(-24 * time.Hour)

	rows, err := d.conn.QueryContext(ctx, `
		SELECT id, strategy, symbol, side, position_side,
		       COALESCE(entry_price, 0), COALESCE(exit_price, 0),
		       quantity, orig_quantity,
		       COALESCE(sl_price, 0), COALESCE(tp1_price, 0),
		       COALESCE(tp2_price, 0), COALESCE(tp3_price, 0),
		       COALESCE(tp_stage, 0), COALESCE(pnl, 0),
		       COALESCE(status, ''), COALESCE(order_id, ''),
		       COALESCE(metadata::text, '{}'),
		       COALESCE(opened_at, NOW()), closed_at
		FROM trades
		WHERE status = 'closed' AND closed_at >= $1 AND closed_at < $2
		ORDER BY closed_at
	`, yStart, yEnd)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var trades []Trade
	for rows.Next() {
		var t Trade
		var meta string
		var closedAt *time.Time
		if err := rows.Scan(&t.ID, &t.Strategy, &t.Symbol, &t.Side, &t.PositionSide,
			&t.EntryPrice, &t.ExitPrice, &t.Quantity, &t.OrigQuantity,
			&t.SLPrice, &t.TP1Price, &t.TP2Price, &t.TP3Price,
			&t.TPStage, &t.PnL,
			&t.Status, &t.OrderID, &meta,
			&t.OpenedAt, &closedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(meta), &t.Metadata)
		t.ClosedAt = closedAt
		trades = append(trades, t)
	}
	return trades, rows.Err()
}
