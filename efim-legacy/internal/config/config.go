package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	General         General         `yaml:"general"`
	Database        Database        `yaml:"database"`
	BingX           BingX           `yaml:"bingx"`
	Breakout        Breakout        `yaml:"breakout"`
	Scalper         Scalper         `yaml:"scalper"`
	PositionManager PositionManager `yaml:"position_manager"`
	Risk            Risk            `yaml:"risk"`
}

type General struct {
	Symbol          string  `yaml:"symbol"`
	Env             string  `yaml:"env"`
	PollIntervalSec int     `yaml:"poll_interval_sec"`
	LogIntervalSec  int     `yaml:"log_interval_sec"`
	Timezone        string  `yaml:"timezone"`
	VirtualBalance  float64 `yaml:"virtual_balance"` // simulate smaller portfolio on VST
	Leverage        int     `yaml:"leverage"`        // perpetual leverage (e.g. 10 for 10x)
}

type Database struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	DBName   string `yaml:"dbname"`
	SSLMode  string `yaml:"sslmode"`
}

func (d Database) DSN() string {
	return fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s search_path=efim,public",
		d.Host, d.Port, d.User, d.Password, d.DBName, d.SSLMode)
}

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

type Breakout struct {
	RangeStartUTC   string  `yaml:"range_start_utc"`
	RangeEndUTC     string  `yaml:"range_end_utc"`
	CloseTimeUTC    string  `yaml:"close_time_utc"`
	SLATRMultiplier float64 `yaml:"sl_atr_multiplier"`
	ATRPeriod       int     `yaml:"atr_period"`
	MinRangePips    int     `yaml:"min_range_pips"`
	MaxRangePips    int     `yaml:"max_range_pips"`
	MaxTradesPerDay int     `yaml:"max_trades_per_day"`
	RiskPct         float64 `yaml:"risk_pct"`
}

func (b Breakout) RangeStart() (int, int) { return parseHHMM(b.RangeStartUTC) }
func (b Breakout) RangeEnd() (int, int)   { return parseHHMM(b.RangeEndUTC) }
func (b Breakout) CloseTime() (int, int)  { return parseHHMM(b.CloseTimeUTC) }

type ScalperSessions struct {
	LondonStartUTC string `yaml:"london_start_utc"`
	LondonEndUTC   string `yaml:"london_end_utc"`
}

type Scalper struct {
	Timeframe           string          `yaml:"timeframe"`
	EMAFast             int             `yaml:"ema_fast"`
	EMASlow             int             `yaml:"ema_slow"`
	RSIPeriod           int             `yaml:"rsi_period"`
	RSIOversold         float64         `yaml:"rsi_oversold"`
	RSIOverbought       float64         `yaml:"rsi_overbought"`
	SLATRMultiplier     float64         `yaml:"sl_atr_multiplier"`
	TPRRRatio           float64         `yaml:"tp_rr_ratio"`
	ATRPeriod           int             `yaml:"atr_period"`
	MaxTradesPerSession int             `yaml:"max_trades_per_session"`
	RiskPct             float64         `yaml:"risk_pct"`
	SpreadMaxPips       int             `yaml:"spread_max_pips"`
	MaxConcurrentPos    int             `yaml:"max_concurrent_positions"`
	Sessions            ScalperSessions `yaml:"sessions"`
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
	return &cfg, nil
}

func parseHHMM(s string) (int, int) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, 0
	}
	return t.Hour(), t.Minute()
}
