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

	// Old code (breakout/scalper/position_manager/risk) keeps loading from
	// YAML; new SHARK code uses these new sections via separate YAML keys
	// (`position_manager_shark`, `risk_shark`) to avoid collisions.
	DryRun      bool            `yaml:"dry_run"`
	Whitelist   []string        `yaml:"whitelist"`
	Coinalyze   CoinalyzeConfig `yaml:"coinalyze"`
	Momentum    MomentumConfig  `yaml:"momentum"`
	PosMgrShark PosMgrConfig    `yaml:"position_manager_shark"`
	RiskShark   RiskConfig      `yaml:"risk_shark"`
	Telegram    TelegramConfig  `yaml:"telegram"`
}

// --- SHARK config types (new) ---

type CoinalyzeConfig struct {
	BaseURL         string `yaml:"base_url"`
	TimeoutSec      int    `yaml:"timeout_sec"`
	PollIntervalSec int    `yaml:"poll_interval_sec"`
}

type MomentumConfig struct {
	OIGrowthThresholdPct      float64  `yaml:"oi_growth_threshold_pct"`
	OIWindowMinutes           int      `yaml:"oi_window_minutes"`
	VolumeSpikeMultiplier     float64  `yaml:"volume_spike_multiplier"`
	VolumeSMAPeriod           int      `yaml:"volume_sma_period"`
	MomentumThresholdPct      float64  `yaml:"momentum_threshold_pct"`
	MomentumWindowHours       int      `yaml:"momentum_window_hours"`
	EMAPeriod                 int      `yaml:"ema_period"`
	EMATimeframe              string   `yaml:"ema_timeframe"`
	MaxSpreadPct              float64  `yaml:"max_spread_pct"`
	MinFundingRatePct         *float64 `yaml:"min_funding_rate_pct"`
	RecentlyTradedWindowHours int      `yaml:"recently_traded_window_hours"`
	TimeWindow                *string  `yaml:"time_window"`
}

type PosMgrConfig struct {
	PreTP1BEMoveHours      int     `yaml:"pre_tp1_be_move_hours"`
	PreTP1MinMFEPct        float64 `yaml:"pre_tp1_min_mfe_pct"`
	PreTP1HardTimeoutHours int     `yaml:"pre_tp1_hard_timeout_hours"`
	PostTP1Timeout         *int    `yaml:"post_tp1_timeout"`
	PostTP2TrailingPct     float64 `yaml:"post_tp2_trailing_pct"`
	TP1Pct                 float64 `yaml:"tp1_pct"`
	TP1ClosePct            int     `yaml:"tp1_close_pct"`
	TP2Pct                 float64 `yaml:"tp2_pct"`
	TP2ClosePct            int     `yaml:"tp2_close_pct"`
	TP3Pct                 float64 `yaml:"tp3_pct"`
	TP3ClosePct            int     `yaml:"tp3_close_pct"`
	SLPct                  float64 `yaml:"sl_pct"`
}

type RiskConfig struct {
	BaseRiskPct float64       `yaml:"base_risk_pct"`
	RiskLadder  RiskLadder    `yaml:"risk_ladder"`
	Cooldown    CooldownCfg   `yaml:"cooldown"`
	HardLimits  HardLimitsCfg `yaml:"hard_limits"`
	PnLSource   string        `yaml:"pnl_source"` // bingx_income | local
}

type RiskLadder struct {
	AllProfitMultiplier float64 `yaml:"all_profit_multiplier"`
	MixedMultiplier     float64 `yaml:"mixed_multiplier"`
	AllLossMultiplier   float64 `yaml:"all_loss_multiplier"`
}

type CooldownCfg struct {
	DailyDDThresholdPct        float64 `yaml:"daily_dd_threshold_pct"`
	DailyDDCooldownHours       int     `yaml:"daily_dd_cooldown_hours"`
	ConsecutiveSLCount         int     `yaml:"consecutive_sl_count"`
	ConsecutiveSLCooldownHours int     `yaml:"consecutive_sl_cooldown_hours"`
}

type HardLimitsCfg struct {
	MaxDailyLossPct float64 `yaml:"max_daily_loss_pct"`
	MaxDrawdownPct  float64 `yaml:"max_drawdown_pct"`
}

type TelegramConfig struct {
	Enabled   bool              `yaml:"enabled"`
	Events    TelegramEvents    `yaml:"events"`
	RateLimit TelegramRateLimit `yaml:"rate_limit"`
}

type TelegramEvents struct {
	TradeOpen       bool `yaml:"trade_open"`
	TPHit           bool `yaml:"tp_hit"`
	BEMove          bool `yaml:"be_move"`
	TradeClose      bool `yaml:"trade_close"`
	RiskStateChange bool `yaml:"risk_state_change"`
	DailySummary    bool `yaml:"daily_summary"`
	Error           bool `yaml:"error"`
}

type TelegramRateLimit struct {
	ErrorDedupWindowMinutes int `yaml:"error_dedup_window_minutes"`
	BurstMaxPerMinute       int `yaml:"burst_max_per_minute"`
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
	// HTF (1h) trend filter
	HTFEnabled            bool    `yaml:"htf_enabled"`
	HTFTimeframe          string  `yaml:"htf_timeframe"`
	HTFEmaPeriod          int     `yaml:"htf_ema_period"`
	HTFSlopeLookbackHours int     `yaml:"htf_slope_lookback_hours"`
	HTFSlopeThresholdPct  float64 `yaml:"htf_slope_threshold_pct"`

	// Dead-ATR floor (skip when market too quiet)
	MinAtrAbs float64 `yaml:"min_atr_abs"`

	// Min TP friction check (TP must cover N× round-trip fee+spread)
	MinTpFrictionMult float64 `yaml:"min_tp_friction_mult"`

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

	// Consecutive-loss circuit breaker.
	// When the last N closed trades are all losses AND the most recent of
	// them closed within CooldownMinutes, the scalper blocks new entries
	// with reason "loss_streak". Automatic unblock when either a winning
	// trade closes (streak broken) or time since last close exceeds
	// cooldown (window moves past the streak).
	// Set MaxConsecutiveLosses = 0 to disable.
	MaxConsecutiveLosses      int `yaml:"max_consecutive_losses"`
	LossStreakCooldownMinutes int `yaml:"loss_streak_cooldown_minutes"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	// Expand ${ENV_VAR} references before parsing. This lets us keep secrets
	// (DB password, API keys, Telegram tokens) out of the committed YAML.
	expanded := []byte(os.ExpandEnv(string(data)))
	cfg := Config{DryRun: true}
	if err := yaml.Unmarshal(expanded, &cfg); err != nil {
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
