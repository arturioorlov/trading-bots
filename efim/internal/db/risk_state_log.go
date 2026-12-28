package db

import (
	"context"
	"database/sql"
	"time"
)

// RiskStateLogEntry records a risk-state transition decision (only on
// transitions, not every tick).
type RiskStateLogEntry struct {
	State               string
	RiskPct             float64
	OpenPositions       int
	UnrealizedPnLUSDT   float64
	DailyRealizedPnLPct float64
	ConsecutiveSLCount  int
	Reason              string
	LoggedAt            time.Time
}

// InsertRiskStateLog appends a new risk-state row.
func (d *DB) InsertRiskStateLog(ctx context.Context, e RiskStateLogEntry) error {
	if e.LoggedAt.IsZero() {
		e.LoggedAt = time.Now().UTC()
	}
	_, err := d.conn.ExecContext(ctx, `
		INSERT INTO risk_state_log
		  (state, risk_pct, open_positions, unrealized_pnl_usdt,
		   daily_realized_pnl_pct, consecutive_sl_count, reason, logged_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
	`, e.State, e.RiskPct, e.OpenPositions, e.UnrealizedPnLUSDT,
		e.DailyRealizedPnLPct, e.ConsecutiveSLCount, e.Reason, e.LoggedAt)
	return err
}

// LatestRiskState returns the most recent risk-state row. If no rows exist,
// returns the zero-value entry and a nil error.
func (d *DB) LatestRiskState(ctx context.Context) (RiskStateLogEntry, error) {
	row := d.conn.QueryRowContext(ctx, `
		SELECT state, risk_pct, open_positions, unrealized_pnl_usdt,
		       daily_realized_pnl_pct, consecutive_sl_count, reason, logged_at
		FROM risk_state_log
		ORDER BY logged_at DESC LIMIT 1
	`)
	var e RiskStateLogEntry
	err := row.Scan(&e.State, &e.RiskPct, &e.OpenPositions, &e.UnrealizedPnLUSDT,
		&e.DailyRealizedPnLPct, &e.ConsecutiveSLCount, &e.Reason, &e.LoggedAt)
	if err == sql.ErrNoRows {
		return e, nil
	}
	return e, err
}
