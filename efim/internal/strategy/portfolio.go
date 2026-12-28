package strategy

import "time"

// OpenPosition is the scanner's view of a single open trade. The fields are
// only what the strategy layer needs — actual exchange detail (orderId, etc)
// stays inside the bingx package.
type OpenPosition struct {
	Symbol        string
	EntryPrice    float64
	Quantity      float64
	UnrealizedPnL float64
	OpenedAt      int64 // unix seconds
	TPStage       int   // 0=pre-TP1, 1=post-TP1, 2=post-TP2
	PeakPrice     float64
}

// Snapshot is the per-tick view of the portfolio that ComputeRiskState reads.
// It's also the input to scanner.tick scheduling decisions.
type Snapshot struct {
	OpenPositions       []OpenPosition
	DailyRealizedPnLPct float64 // negative = day in red
	ConsecutiveSLCount  int
	TotalDrawdownPct    float64   // running peak-to-trough on equity, positive number
	LastSLClosedAt      time.Time // when the most recent SL-streak trade closed (for cooldown expiry)
}

// PortfolioConfig is the risk ladder parameters. Source of truth lives in

type PortfolioConfig struct {
	BaseRiskPct                float64
	AllProfitMultiplier        float64
	MixedMultiplier            float64
	AllLossMultiplier          float64
	DailyDDThresholdPct        float64
	DailyDDCooldownHours       int
	ConsecutiveSLCount         int
	ConsecutiveSLCooldownHours int
	MaxDailyLossPct            float64
	MaxDrawdownPct             float64
}

// ComputeRiskState returns (state, risk_pct) for the next entry given the
// current Snapshot. State is one of:
//
//	HARD_STOP_PERMA   — equity below MaxDrawdown, bot stopped permanently
//	HARD_STOP_DAY     — daily loss ≥ MaxDailyLossPct, no new trades today
//	COOLDOWN_STREAK   — N consecutive SLs, cooldown timer active
//	COOLDOWN_DD       — daily DD ≥ threshold, soft cooldown
//	COLD_START        — no open positions, base risk
//	ALL_PROFIT        — every open trade in profit, scale up
//	ALL_LOSS          — every open trade in loss, scale down
//	MIXED             — some win some lose, base risk
//
// Order matters: hard limits and cooldowns short-circuit before the position
// ladder so a bot in stop mode can never accidentally re-enter.
func ComputeRiskState(cfg PortfolioConfig, s Snapshot) (string, float64) {
	if cfg.MaxDrawdownPct > 0 && s.TotalDrawdownPct >= cfg.MaxDrawdownPct {
		return "HARD_STOP_PERMA", 0
	}
	if cfg.MaxDailyLossPct > 0 && -s.DailyRealizedPnLPct >= cfg.MaxDailyLossPct {
		return "HARD_STOP_DAY", 0
	}
	if cfg.ConsecutiveSLCount > 0 && s.ConsecutiveSLCount >= cfg.ConsecutiveSLCount {
		// Only enter cooldown if the timer hasn't expired yet.
		// If ConsecutiveSLCooldownHours==0 or LastSLClosedAt is zero, cooldown is
		// indefinite (legacy behaviour). Otherwise expire after the configured window.
		cooldownActive := true
		if cfg.ConsecutiveSLCooldownHours > 0 && !s.LastSLClosedAt.IsZero() {
			cooldownEnd := s.LastSLClosedAt.Add(time.Duration(cfg.ConsecutiveSLCooldownHours) * time.Hour)
			if time.Now().After(cooldownEnd) {
				cooldownActive = false
			}
		}
		if cooldownActive {
			return "COOLDOWN_STREAK", 0
		}
	}
	if cfg.DailyDDThresholdPct > 0 && -s.DailyRealizedPnLPct >= cfg.DailyDDThresholdPct {
		return "COOLDOWN_DD", 0
	}

	if len(s.OpenPositions) == 0 {
		return "COLD_START", cfg.BaseRiskPct
	}

	allProfit, allLoss := true, true
	for _, p := range s.OpenPositions {
		if p.UnrealizedPnL < 0 {
			allProfit = false
		}
		if p.UnrealizedPnL >= 0 {
			allLoss = false
		}
	}
	switch {
	case allProfit:
		return "ALL_PROFIT", cfg.BaseRiskPct * cfg.AllProfitMultiplier
	case allLoss:
		return "ALL_LOSS", cfg.BaseRiskPct * cfg.AllLossMultiplier
	default:
		return "MIXED", cfg.BaseRiskPct * cfg.MixedMultiplier
	}
}
