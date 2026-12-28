// Command momentum scans leveraged markets and manages positions.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"example.com/trading-bots/momentum/internal/bingx"
	"example.com/trading-bots/momentum/internal/coinalyze"
	"example.com/trading-bots/momentum/internal/config"
	"example.com/trading-bots/momentum/internal/db"
	"example.com/trading-bots/momentum/internal/logger"
	"example.com/trading-bots/momentum/internal/notify"
	"example.com/trading-bots/momentum/internal/strategy"
)

func main() {
	cfgPath := flag.String("config", "config.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FATAL: load config: %s\n", err)
		os.Exit(1)
	}

	logger.Info("momentum scanner starting", map[string]interface{}{
		"env":             cfg.General.Env,
		"dry_run":         cfg.DryRun,
		"whitelist_size":  len(cfg.Whitelist),
		"virtual_balance": cfg.General.VirtualBalance,
		"leverage":        cfg.General.Leverage,
		"poll_interval_s": cfg.General.PollIntervalSec,
	})

	// DB.
	dsn := os.Getenv("EFIM_DATABASE_DSN")
	if dsn == "" {
		logger.Error("EFIM_DATABASE_DSN is required")
		os.Exit(1)
	}
	database, err := db.New(dsn)
	if err != nil {
		logger.Error("db connect failed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}
	defer database.Close()

	logger.Info("database connected")

	apiKey := os.Getenv("BINGX_API_KEY")
	secretKey := os.Getenv("BINGX_SECRET_KEY")
	if apiKey == "" || secretKey == "" {
		logger.Error("BINGX_API_KEY and BINGX_SECRET_KEY are required")
		os.Exit(1)
	}

	// BingX client + connectivity check.
	baseURLs := cfg.BingX.GetBaseURLs(cfg.General.Env)
	bxClient := bingx.NewClient(apiKey, secretKey, baseURLs, cfg.BingX.TimeoutSec, cfg.BingX.RecvWindow)
	if _, err := bxClient.GetBalance(); err != nil {
		logger.Error("BingX connection test failed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}
	logger.Info("BingX connected")

	// Coinalyze client.
	coClient := coinalyze.New(cfg.Coinalyze.BaseURL, os.Getenv("COINALYZE_API_KEY"), cfg.Coinalyze.TimeoutSec)

	// Notifier: Telegram client (Phase 3 / Task 20). Falls back to no-op
	// when cfg.Telegram.Enabled is false or the bot token is unset, so the
	// scanner runs identically with or without TG creds.
	notifier := notify.NewTelegram(notify.Config{
		Enabled:                 cfg.Telegram.Enabled,
		BotToken:                os.Getenv("TELEGRAM_BOT_TOKEN"),
		ChatID:                  os.Getenv("TELEGRAM_CHAT_ID"),
		ErrorDedupWindowMinutes: cfg.Telegram.RateLimit.ErrorDedupWindowMinutes,
	})
	defer notifier.Stop()

	// Build the scanner config from YAML — see converters at the bottom.
	scanCfg := strategy.ScannerConfig{
		Whitelist:              cfg.Whitelist,
		Momentum:               toMomentumConfig(cfg.Momentum),
		PosMgr:                 toPosMgrConfig(cfg.PosMgrShark),
		Portfolio:              toPortfolioConfig(cfg.RiskShark),
		MaxConcurrentPositions: 3,
		VirtualBalance:         cfg.General.VirtualBalance,
		Leverage:               cfg.General.Leverage,
		DryRun:                 cfg.DryRun,
	}
	scanner := strategy.NewScanner(scanCfg, bxClient, coClient, database, notifier, cfg.General.PollIntervalSec)

	// Set DB state for the dashboard so it reflects "running" state.
	startCtx := context.Background()
	_ = database.SetState(startCtx, "status", "running")
	_ = database.SetState(startCtx, "started_at", "")

	// Graceful shutdown.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		logger.Info("signal received, stopping scanner")
		cancel()
	}()

	if err := scanner.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		logger.Error("scanner.crashed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}
	logger.Info("momentum scanner stopped")
}

// --- Config converters ---
//
// We keep YAML-shaped types in `internal/config` and strategy-domain types
// in `internal/strategy`. These trivial converters live here so neither
// package imports the other (avoiding a cycle and keeping strategy
// testable without a YAML).

func toMomentumConfig(m config.MomentumConfig) strategy.MomentumConfig {
	return strategy.MomentumConfig{
		OIGrowthThresholdPct:      m.OIGrowthThresholdPct,
		OIWindowMinutes:           m.OIWindowMinutes,
		VolumeSpikeMultiplier:     m.VolumeSpikeMultiplier,
		VolumeSMAPeriod:           m.VolumeSMAPeriod,
		MomentumThresholdPct:      m.MomentumThresholdPct,
		MomentumWindowHours:       m.MomentumWindowHours,
		EMAPeriod:                 m.EMAPeriod,
		EMATimeframe:              m.EMATimeframe,
		MaxSpreadPct:              m.MaxSpreadPct,
		MinFundingRatePct:         m.MinFundingRatePct,
		RecentlyTradedWindowHours: m.RecentlyTradedWindowHours,
		TimeWindow:                m.TimeWindow,
	}
}

func toPosMgrConfig(p config.PosMgrConfig) strategy.PosMgrConfig {
	return strategy.PosMgrConfig{
		PreTP1BEMoveHours:      p.PreTP1BEMoveHours,
		PreTP1MinMFEPct:        p.PreTP1MinMFEPct,
		PreTP1HardTimeoutHours: p.PreTP1HardTimeoutHours,
		PostTP1Timeout:         p.PostTP1Timeout,
		PostTP2TrailingPct:     p.PostTP2TrailingPct,
		TP1Pct:                 p.TP1Pct,
		TP1ClosePct:            p.TP1ClosePct,
		TP2Pct:                 p.TP2Pct,
		TP2ClosePct:            p.TP2ClosePct,
		TP3Pct:                 p.TP3Pct,
		TP3ClosePct:            p.TP3ClosePct,
		SLPct:                  p.SLPct,
	}
}

func toPortfolioConfig(r config.RiskConfig) strategy.PortfolioConfig {
	return strategy.PortfolioConfig{
		BaseRiskPct:                r.BaseRiskPct,
		AllProfitMultiplier:        r.RiskLadder.AllProfitMultiplier,
		MixedMultiplier:            r.RiskLadder.MixedMultiplier,
		AllLossMultiplier:          r.RiskLadder.AllLossMultiplier,
		DailyDDThresholdPct:        r.Cooldown.DailyDDThresholdPct,
		DailyDDCooldownHours:       r.Cooldown.DailyDDCooldownHours,
		ConsecutiveSLCount:         r.Cooldown.ConsecutiveSLCount,
		ConsecutiveSLCooldownHours: r.Cooldown.ConsecutiveSLCooldownHours,
		MaxDailyLossPct:            r.HardLimits.MaxDailyLossPct,
		MaxDrawdownPct:             r.HardLimits.MaxDrawdownPct,
	}
}
