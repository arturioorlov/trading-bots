package db

import (
	"context"
	"time"
)

// ScanLogEntry represents a single scanner-tick decision for a symbol.
type ScanLogEntry struct {
	Symbol      string
	ScannedAt   time.Time // zero = NOW()
	SetupFired  bool
	SkipReason  string
	OIDeltaPct  *float64
	VolumeRatio *float64
	MomentumPct *float64
	AboveEMA50  *bool
	SpreadPct   *float64
	DryRun      bool
}

// InsertScanLog records a scanner-tick decision row.
func (d *DB) InsertScanLog(ctx context.Context, e ScanLogEntry) error {
	scannedAt := e.ScannedAt
	if scannedAt.IsZero() {
		scannedAt = time.Now().UTC()
	}
	_, err := d.conn.ExecContext(ctx, `
		INSERT INTO scan_log
		  (symbol, scanned_at, setup_fired, skip_reason,
		   oi_delta_pct, volume_ratio, momentum_pct, above_ema50,
		   spread_pct, dry_run)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, e.Symbol, scannedAt, e.SetupFired, e.SkipReason,
		e.OIDeltaPct, e.VolumeRatio, e.MomentumPct, e.AboveEMA50,
		e.SpreadPct, e.DryRun)
	return err
}

// RecentSetupsFired returns the N most recent fired-setup scan rows.
func (d *DB) RecentSetupsFired(ctx context.Context, limit int) ([]ScanLogEntry, error) {
	rows, err := d.conn.QueryContext(ctx, `
		SELECT symbol, scanned_at, setup_fired, skip_reason,
		       oi_delta_pct, volume_ratio, momentum_pct, above_ema50,
		       spread_pct, dry_run
		FROM scan_log
		WHERE setup_fired = true
		ORDER BY scanned_at DESC LIMIT $1
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ScanLogEntry
	for rows.Next() {
		var e ScanLogEntry
		if err := rows.Scan(&e.Symbol, &e.ScannedAt, &e.SetupFired, &e.SkipReason,
			&e.OIDeltaPct, &e.VolumeRatio, &e.MomentumPct, &e.AboveEMA50,
			&e.SpreadPct, &e.DryRun); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PruneScanLogOlderThan deletes scan_log rows older than age. Returns rows affected.
func (d *DB) PruneScanLogOlderThan(ctx context.Context, age time.Duration) (int64, error) {
	res, err := d.conn.ExecContext(ctx,
		`DELETE FROM scan_log WHERE scanned_at < $1`,
		time.Now().UTC().Add(-age))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
