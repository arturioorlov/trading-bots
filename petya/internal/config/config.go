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
	Strategy        Strategy        `yaml:"strategy"`
	Anchors         Anchors         `yaml:"anchors"`
	PositionManager PositionManager `yaml:"position_manager"`
	Risk            Risk            `yaml:"risk"`
	Pause           Pause           `yaml:"pause"`
}

type General struct {
	Symbol          string  `yaml:"symbol"`
	Env             string  `yaml:"env"`
	PollIntervalSec int     `yaml:"poll_interval_sec"`
	LogIntervalSec  int     `yaml:"log_interval_sec"`
	Timezone        string  `yaml:"timezone"`
	VirtualBalance  float64 `yaml:"virtual_balance"`
	Leverage        int     `yaml:"leverage"`
	QtyPrecision    int     `yaml:"qty_precision"`
	PriceScale      int     `yaml:"price_scale"`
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

type Strategy struct {
	PrimaryTimeframe   string  `yaml:"primary_timeframe"`
	SecondaryTimeframe string  `yaml:"secondary_timeframe"`

	RSIPeriod     int     `yaml:"rsi_period"`
	RSILongMax    float64 `yaml:"rsi_long_max"`
	RSIShortMin   float64 `yaml:"rsi_short_min"`

	WickRejectionMinPct float64 `yaml:"wick_rejection_min_pct"`
	VolumeMAPeriod      int     `yaml:"volume_ma_period"`
	VolumeMultiplier    float64 `yaml:"volume_multiplier"`

	ProximityToAvwapPct float64 `yaml:"proximity_to_avwap_pct"`
	ConfluenceBonusPct  float64 `yaml:"confluence_bonus_pct"`

	StopDistancePct       float64 `yaml:"stop_distance_pct"`
	WeekendSizeMultiplier float64 `yaml:"weekend_size_multiplier"`
	RangeBreakHigh        float64 `yaml:"range_break_high"`
	RangeBreakLow         float64 `yaml:"range_break_low"`
	MaxConsecutiveStops   int     `yaml:"max_consecutive_stops"`

	TradingSessions []TradingSession `yaml:"trading_sessions"`
}

type Anchors struct {
	SwingLookbackBars    int     `yaml:"swing_lookback_bars"`
	MinReversalPct       float64 `yaml:"min_reversal_pct"`
	MaxActive            int     `yaml:"max_active"`
	RefreshIntervalHours int     `yaml:"refresh_interval_hours"`
	HistoryDays          int     `yaml:"history_days"`
}

type PositionManager struct {
	TP1ATRMult  float64 `yaml:"tp1_atr_mult"`
	TP1ClosePct int     `yaml:"tp1_close_pct"`
	TP2ATRMult  float64 `yaml:"tp2_atr_mult"`
	TP2ClosePct int     `yaml:"tp2_close_pct"`
	TP3ATRMult  float64 `yaml:"tp3_atr_mult"`
	TP3ClosePct int     `yaml:"tp3_close_pct"`
}

type Risk struct {
	MaxDailyLossPct  float64 `yaml:"max_daily_loss_pct"`
	MaxDrawdownPct   float64 `yaml:"max_drawdown_pct"`
	MaxConcurrentPos int     `yaml:"max_concurrent_positions"`
	MaxPositionSize  float64 `yaml:"max_position_size"`
	RiskPerTradePct  float64 `yaml:"risk_per_trade_pct"`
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

func parseHHMM(s string) (int, int) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, 0
	}
	return t.Hour(), t.Minute()
}

func ParseHHMM(s string) (int, int) {
	return parseHHMM(s)
}
