package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Saxo     SaxoConfig     `yaml:"saxo"`
	Breakout BreakoutConfig `yaml:"breakout"`
	Scalper  ScalperConfig  `yaml:"scalper"`
	Risk     RiskConfig     `yaml:"risk"`
	Database DBConfig       `yaml:"-"`
	LogLevel string         `yaml:"log_level"`
}

type SaxoConfig struct {
	BaseURL      string `yaml:"base_url"`
	WsURL        string `yaml:"ws_url"`
	TokenURL     string `yaml:"token_url"`
	ClientID     string `yaml:"-"`
	ClientSecret string `yaml:"-"`
	AccountKey   string `yaml:"-"`
	UIC          int    `yaml:"uic"`
	AssetType    string `yaml:"asset_type"`
}

type BreakoutConfig struct {
	Enabled          bool    `yaml:"enabled"`
	RangeStartUTC    string  `yaml:"range_start_utc"`
	RangeEndUTC      string  `yaml:"range_end_utc"`
	CloseTimeUTC     string  `yaml:"close_time_utc"`
	SLATRMultiplier  float64 `yaml:"sl_atr_multiplier"`
	ATRPeriod        int     `yaml:"atr_period"`
	HTFTrendSMA      int     `yaml:"htf_trend_sma"`
	MinRangePips     int     `yaml:"min_range_pips"`
	MaxRangePips     int     `yaml:"max_range_pips"`
	MaxTradesPerDay  int     `yaml:"max_trades_per_day"`
	RiskPct          float64 `yaml:"risk_pct"`
}

type SessionTimes struct {
	LondonStartUTC string `yaml:"london_start_utc"`
	LondonEndUTC   string `yaml:"london_end_utc"`
	NYStartUTC     string `yaml:"ny_start_utc"`
	NYEndUTC       string `yaml:"ny_end_utc"`
}

type ScalperConfig struct {
	Enabled            bool         `yaml:"enabled"`
	Timeframe          string       `yaml:"timeframe"`
	EMAFast            int          `yaml:"ema_fast"`
	EMASlow            int          `yaml:"ema_slow"`
	RSIPeriod          int          `yaml:"rsi_period"`
	RSIOversold        float64      `yaml:"rsi_oversold"`
	RSIOverbought      float64      `yaml:"rsi_overbought"`
	SLATRMultiplier    float64      `yaml:"sl_atr_multiplier"`
	TPRRRatio          float64      `yaml:"tp_rr_ratio"`
	ATRPeriod          int          `yaml:"atr_period"`
	MaxTradesPerSession int         `yaml:"max_trades_per_session"`
	RiskPct            float64      `yaml:"risk_pct"`
	Sessions           SessionTimes `yaml:"sessions"`
	SpreadMaxPips      int          `yaml:"spread_max_pips"`
	BreakevenAtRR      float64      `yaml:"breakeven_at_rr"`
}

type RiskConfig struct {
	MaxDailyLossPct      float64 `yaml:"max_daily_loss_pct"`
	MaxDrawdownPct       float64 `yaml:"max_drawdown_pct"`
	MaxConcurrentPos     int     `yaml:"max_concurrent_positions"`
	MaxPositionOz        float64 `yaml:"max_position_oz"`
}

type DBConfig struct {
	dsn string
}

func (d DBConfig) DSN() string { return d.dsn }

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	cfg.Database.dsn = os.Getenv("DATABASE_URL")
	if cfg.Database.dsn == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	cfg.Saxo.ClientID = os.Getenv("SAXO_CLIENT_ID")
	cfg.Saxo.ClientSecret = os.Getenv("SAXO_CLIENT_SECRET")
	cfg.Saxo.AccountKey = os.Getenv("SAXO_ACCOUNT_KEY")
	if cfg.Saxo.ClientID == "" || cfg.Saxo.ClientSecret == "" || cfg.Saxo.AccountKey == "" {
		return nil, fmt.Errorf("missing Saxo environment credentials")
	}
	return &cfg, nil
}
