BEGIN;

ALTER TABLE momentum.trades
  ADD COLUMN IF NOT EXISTS entry_oi_delta_pct DECIMAL(8,2),
  ADD COLUMN IF NOT EXISTS entry_volume_ratio DECIMAL(8,2),
  ADD COLUMN IF NOT EXISTS entry_momentum_pct DECIMAL(8,2),
  ADD COLUMN IF NOT EXISTS risk_pct_used DECIMAL(5,2),
  ADD COLUMN IF NOT EXISTS pnl_realized_bingx DECIMAL(20,8),
  ADD COLUMN IF NOT EXISTS closed_reason VARCHAR(30);

CREATE INDEX IF NOT EXISTS idx_trades_symbol ON momentum.trades(symbol);

CREATE INDEX IF NOT EXISTS idx_trades_opened_at ON momentum.trades(opened_at DESC);

CREATE TABLE IF NOT EXISTS momentum.oi_history (
  id BIGSERIAL PRIMARY KEY,
  symbol VARCHAR(20) NOT NULL,
  oi_value DECIMAL(20,4) NOT NULL,
  funding_rate DECIMAL(12,8),
  fetched_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_oi_history_symbol_time
  ON momentum.oi_history(symbol, fetched_at DESC);

CREATE TABLE IF NOT EXISTS momentum.scan_log (
  id BIGSERIAL PRIMARY KEY,
  symbol VARCHAR(20) NOT NULL,
  scanned_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  setup_fired BOOLEAN NOT NULL,
  skip_reason VARCHAR(50),
  oi_delta_pct DECIMAL(8,2),
  volume_ratio DECIMAL(8,2),
  momentum_pct DECIMAL(8,2),
  above_ema50 BOOLEAN,
  spread_pct DECIMAL(8,4),
  dry_run BOOLEAN NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_scan_log_time
  ON momentum.scan_log(scanned_at DESC);

CREATE INDEX IF NOT EXISTS idx_scan_log_setup_fired
  ON momentum.scan_log(setup_fired, scanned_at DESC) WHERE setup_fired = true;

CREATE TABLE IF NOT EXISTS momentum.risk_state_log (
  id BIGSERIAL PRIMARY KEY,
  state VARCHAR(30) NOT NULL,
  risk_pct DECIMAL(5,2) NOT NULL,
  open_positions INT,
  unrealized_pnl_usdt DECIMAL(20,4),
  daily_realized_pnl_pct DECIMAL(8,2),
  consecutive_sl_count INT,
  reason TEXT,
  logged_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_risk_state_log_time
  ON momentum.risk_state_log(logged_at DESC);

COMMIT;

