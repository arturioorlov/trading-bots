package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	General         General         `yaml:"general"`
	Database        Database        `yaml:"-"`
	BingX           BingX           `yaml:"bingx"`
	Scalper         Scalper         `yaml:"scalper"`
	PositionManager PositionManager `yaml:"position_manager"`
	Pause           Pause           `yaml:"pause"`
	Risk            Risk            `yaml:"risk"`
}

type General struct {
	Symbol          string  `yaml:"symbol"`
	Env             string  `yaml:"env"`
	PollIntervalSec int     `yaml:"poll_interval_sec"`
	LogIntervalSec  int     `yaml:"log_interval_sec"`
	Timezone        string  `yaml:"timezone"`
	VirtualBalance  float64 `yaml:"virtual_balance"`
	Leverage        int     `yaml:"leverage"`
	PriceScale      int     `yaml:"price_scale"`
	QtyPrecision    int     `yaml:"qty_precision"`
}

func (g General) GetPriceScale() int {
	if g.PriceScale <= 0 {
		return 100
	}
	return g.PriceScale
}

func (g General) GetQtyPrecision() int {
	if g.QtyPrecision <= 0 {
		return 3
	}
	return g.QtyPrecision
}

type Database struct {
	dsn string
}

func (d Database) DSN() string { return d.dsn }

type BingX struct {
	BaseURLs   map[string][]string `yaml:"base_urls"`
	TimeoutSec int                 `yaml:"timeout_sec"`
	RecvWindow int                 `yaml:"recv_window"`
}

func (b BingX) GetBaseURLs(env string) []string {
	if urls, ok := b.BaseURLs[env]; ok {
		return urls
	}
	return b.BaseURLs["prod-live"]
}

type TradingSession struct {
	Name     string `yaml:"name"`
	StartUTC string `yaml:"start_utc"`
	EndUTC   string `yaml:"end_utc"`
}

type Scalper struct {
	Timeframe            string  `yaml:"timeframe"`
	BBPeriod             int     `yaml:"bb_period"`
	BBStdDev             float64 `yaml:"bb_std_dev"`
	RSIPeriod            int     `yaml:"rsi_period"`
	RSILongMax           float64 `yaml:"rsi_long_max"`
	RSIShortMin          float64 `yaml:"rsi_short_min"`
	StochRSIPeriod       int     `yaml:"stoch_rsi_period"`
	StochRSIK            int     `yaml:"stoch_rsi_k"`
	StochRSID            int     `yaml:"stoch_rsi_d"`
	StochRSILongMax      float64 `yaml:"stoch_rsi_long_max"`
	StochRSIShortMin     float64 `yaml:"stoch_rsi_short_min"`
	VolumeMA             int     `yaml:"volume_ma"`
	VolumeMultiplier     float64 `yaml:"volume_multiplier"`
	BBWMin               float64 `yaml:"bbw_min"`
	BBWMax               float64 `yaml:"bbw_max"`
	StopDistancePct      float64 `yaml:"stop_distance_pct"`
	RiskPct              float64 `yaml:"risk_pct"`
	MaxConcurrentPos     int     `yaml:"max_concurrent_positions"`
	MaxConsecutiveStops  int     `yaml:"max_consecutive_stops"`
	SpreadMaxPips        int     `yaml:"spread_max_pips"`
	TradingSessions      []TradingSession `yaml:"trading_sessions"`
}

func (s Scalper) GetTradingSessions() []TradingSession {
	if len(s.TradingSessions) > 0 {
		return s.TradingSessions
	}
	return []TradingSession{{Name: "24h", StartUTC: "00:00", EndUTC: "23:59"}}
}

type PositionManager struct {
	TP1ClosePct int `yaml:"tp1_close_pct"`
	TP2ClosePct int `yaml:"tp2_close_pct"`
}

type Pause struct {
	BBWMax  float64       `yaml:"bbw_max"`
	Windows []PauseWindow `yaml:"windows"`
}

type PauseWindow struct {
	Start  string `yaml:"start"`
	End    string `yaml:"end"`
	Reason string `yaml:"reason"`
}

func (w PauseWindow) ParsedRange() (time.Time, time.Time) {
	layout := "2006-01-02 15:04 MST"
	start, _ := time.Parse(layout, w.Start)
	end, _ := time.Parse(layout, w.End)
	return start, end
}

type Risk struct {
	MaxDailyLossPct      float64 `yaml:"max_daily_loss_pct"`
	MaxDrawdownPct       float64 `yaml:"max_drawdown_pct"`
	MaxConcurrentPos     int     `yaml:"max_concurrent_positions"`
	MaxPositionSize      float64 `yaml:"max_position_size"`
}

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
	return &cfg, nil
}
