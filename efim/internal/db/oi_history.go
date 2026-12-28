package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrNoOIHistory is returned when no OI history rows exist for a symbol.
var ErrNoOIHistory = errors.New("no OI history rows for symbol")

// InsertOI inserts a new OI snapshot for the symbol.
func (d *DB) InsertOI(ctx context.Context, symbol string, oiValue float64, fundingRate *float64, fetchedAt time.Time) error {
	_, err := d.conn.ExecContext(ctx, `
		INSERT INTO oi_history (symbol, oi_value, funding_rate, fetched_at)
		VALUES ($1, $2, $3, $4)
	`, symbol, oiValue, fundingRate, fetchedAt)
	return err
}

// LatestOI returns the most recent OI value and its fetched_at for the symbol.
func (d *DB) LatestOI(ctx context.Context, symbol string) (oiValue float64, fetchedAt time.Time, err error) {
	row := d.conn.QueryRowContext(ctx, `
		SELECT oi_value, fetched_at FROM oi_history
		WHERE symbol = $1 ORDER BY fetched_at DESC LIMIT 1
	`, symbol)
	err = row.Scan(&oiValue, &fetchedAt)
	if err == sql.ErrNoRows {
		return 0, time.Time{}, ErrNoOIHistory
	}
	return
}

// OIDeltaPctSince returns the percentage change between the most recent OI
// and the OI at or just before now-window.
func (d *DB) OIDeltaPctSince(ctx context.Context, symbol string, window time.Duration) (float64, error) {
	cutoff := time.Now().UTC().Add(-window)
	row := d.conn.QueryRowContext(ctx, `
		WITH ordered AS (
			SELECT oi_value, fetched_at FROM oi_history
			WHERE symbol = $1 ORDER BY fetched_at DESC LIMIT 1
		), reference AS (
			SELECT oi_value FROM oi_history
			WHERE symbol = $1 AND fetched_at <= $2
			ORDER BY fetched_at DESC LIMIT 1
		)
		SELECT (o.oi_value - r.oi_value) / r.oi_value * 100
		FROM ordered o, reference r
	`, symbol, cutoff)
	var delta float64
	if err := row.Scan(&delta); err != nil {
		if err == sql.ErrNoRows {
			return 0, ErrNoOIHistory
		}
		return 0, err
	}
	return delta, nil
}

// PruneOIOlderThan deletes OI rows older than the given age. Returns rows affected.
func (d *DB) PruneOIOlderThan(ctx context.Context, age time.Duration) (int64, error) {
	res, err := d.conn.ExecContext(ctx,
		`DELETE FROM oi_history WHERE fetched_at < $1`,
		time.Now().UTC().Add(-age))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
