package config

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// Mode represents the trading mode
type Mode string

const (
	ModeSim  Mode = "sim"
	ModeLive Mode = "live"
)

// DatabaseConfig holds PostgreSQL connection settings
type DatabaseConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	DBName   string `yaml:"dbname"`
	SSLMode  string `yaml:"sslmode"`
}

func (d DatabaseConfig) DSN() string {
	parts := []string{
		fmt.Sprintf("host=%s", d.Host),
		fmt.Sprintf("port=%d", d.Port),
		fmt.Sprintf("user=%s", d.User),
		fmt.Sprintf("dbname=%s", d.DBName),
		fmt.Sprintf("sslmode=%s", d.SSLMode),
	}
	if d.Password != "" {
		parts = append(parts, fmt.Sprintf("password=%s", d.Password))
	}
	return strings.Join(parts, " ")
}

// CircuitBreakerConfig holds circuit breaker settings
type CircuitBreakerConfig struct {
	MaxDailyLoss     float64 `yaml:"max_daily_loss"`
	MaxErrorRate     float64 `yaml:"max_error_rate"`
	MinWalletBalance float64 `yaml:"min_wallet_balance"`
	CooldownSeconds  int     `yaml:"cooldown_seconds"`
}

// WalletConfig holds wallet/auth settings (loaded from env)
type WalletConfig struct {
	PrivateKey string
	APIKey     string
	APISecret  string
	Passphrase string
	FunderAddr string
}

func LoadWalletFromEnv() WalletConfig {
	return WalletConfig{
		PrivateKey: os.Getenv("POLY_PRIVATE_KEY"),
		APIKey:     os.Getenv("POLY_API_KEY"),
		APISecret:  os.Getenv("POLY_API_SECRET"),
		Passphrase: os.Getenv("POLY_PASSPHRASE"),
		FunderAddr: os.Getenv("POLY_FUNDER_ADDRESS"),
	}
}

// SimConfig holds simulation mode settings
type SimConfig struct {
	InitialBalance  float64 `yaml:"initial_balance"`
	SlippageBps     int     `yaml:"slippage_bps"`
	FillProbability float64 `yaml:"fill_probability"`
	MaxPositions    int     `yaml:"max_positions"`      // Max open positions
	MaxPerMarketPct float64 `yaml:"max_per_market_pct"` // Max % of balance per market
}

// SniperTier represents a price tier for penny sniper
type SniperTier struct {
	Price  float64 `yaml:"price"`
	Weight float64 `yaml:"weight"`
}

// SniperConfig holds sniper-specific settings
type SniperConfig struct {
	MaxPricePerShare       float64      `yaml:"max_price_per_share"`
	MinLiquidity           float64      `yaml:"min_liquidity"`
	MinVolume              float64      `yaml:"min_volume"`
	StakePerTrade          float64      `yaml:"stake_per_trade"`
	MaxDailySpend          float64      `yaml:"max_daily_spend"`
	MaxOpenPositions       int          `yaml:"max_open_positions"`
	AutoRedeem             bool         `yaml:"auto_redeem"`
	Tiers                  []SniperTier `yaml:"tiers"`
	MarketExpiryGuardSecs  int          `yaml:"market_expiry_guard_seconds"`
	TakeProfitMultiplier   float64      `yaml:"take_profit_multiplier"`
	StopLossMultiplier     float64      `yaml:"stop_loss_multiplier"`
	CheckPositionsInterval int          `yaml:"check_positions_interval"`
	MaxDaysToResolution    int          `yaml:"max_days_to_resolution"`
	MinDaysToResolution    int          `yaml:"min_days_to_resolution"`
}

// MakerConfig holds market maker settings
type MakerConfig struct {
	TargetSpread      float64  `yaml:"target_spread"`
	MinSpread         float64  `yaml:"min_spread"`
	MaxSpread         float64  `yaml:"max_spread"`
	PositionPerMarket float64  `yaml:"position_per_market"`
	MaxInventorySkew  float64  `yaml:"max_inventory_skew"`
	Markets           []string `yaml:"markets"`
	RequoteIntervalMs int      `yaml:"requote_interval_ms"`
	MaxOpenOrders     int      `yaml:"max_open_orders"`
	DynamicSpread     bool     `yaml:"dynamic_spread"`
}

// CopyConfig holds copy trader settings
type CopyConfig struct {
	CopyMultiplier   float64  `yaml:"copy_multiplier"`
	MaxCopyPerTrade  float64  `yaml:"max_copy_per_trade"`
	FixedStake       float64  `yaml:"fixed_stake"` // If > 0, use this fixed $ amount per trade
	MinDelayMs       int      `yaml:"min_delay_ms"`
	MaxDailySpend    float64  `yaml:"max_daily_spend"`
	MaxOpenPositions int      `yaml:"max_open_positions"`
	Watchlist        []string `yaml:"watchlist"`
	Proportional     bool     `yaml:"proportional"`   // If true, copy proportional to whale's portfolio
	OurBalance       float64  `yaml:"our_balance"`    // Our reference balance for proportional sizing
	MinCopyStake     float64  `yaml:"min_copy_stake"` // Min $ per trade (skip below this)
}

// BotConfig is the full configuration for any bot
type BotConfig struct {
	Sniper         *SniperConfig        `yaml:"sniper,omitempty"`
	Maker          *MakerConfig         `yaml:"maker,omitempty"`
	Copy           *CopyConfig          `yaml:"copy,omitempty"`
	CircuitBreaker CircuitBreakerConfig `yaml:"circuit_breaker"`
	Database       DatabaseConfig       `yaml:"database"`
	Sim            SimConfig            `yaml:"sim"`
	DryRun         bool                 `yaml:"dry_run"`
	LogLevel       string               `yaml:"log_level"`
}

// GetMode returns the current mode based on DryRun flag
func (c *BotConfig) GetMode() Mode {
	if c.DryRun {
		return ModeSim
	}
	return ModeLive
}

// LoadConfig reads and parses a YAML config file
func LoadConfig(path string) (*BotConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	cfg := &BotConfig{
		// Defaults
		Sim: SimConfig{
			SlippageBps:     10,
			FillProbability: 0.95,
			MaxPositions:    200,
			MaxPerMarketPct: 10,
		},
		DryRun:   true, // SAFE DEFAULT
		LogLevel: "info",
	}

	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}

	return cfg, nil
}
