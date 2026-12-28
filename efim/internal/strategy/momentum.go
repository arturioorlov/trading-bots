package strategy

import "time"

// MomentumConfig is the SHARK setup-detector configuration. The five hard
// conditions: OI growth, vol spike, momentum, EMA50 trend, spread.

type MomentumConfig struct {
	OIGrowthThresholdPct      float64
	OIWindowMinutes           int
	VolumeSpikeMultiplier     float64
	VolumeSMAPeriod           int
	MomentumThresholdPct      float64
	MomentumWindowHours       int
	EMAPeriod                 int
	EMATimeframe              string
	MaxSpreadPct              float64
	MinFundingRatePct         *float64
	RecentlyTradedWindowHours int
	TimeWindow                *string
}

// MomentumInput is the snapshot the scanner passes to Eval per symbol.
// Candles are H1, oldest first; OIDeltaPct is computed by the scanner from
// oi_history; Spread is (ask-bid)/last * 100.
type MomentumInput struct {
	Symbol      string
	Candles     []Candle
	OIDeltaPct  float64
	Spread      float64
	FundingRate float64
	Now         time.Time
}

// MomentumResult is the per-symbol Eval verdict, persisted to scan_log on
// every tick (whether the setup fired or not — scan_log is the audit trail).
type MomentumResult struct {
	Symbol      string
	SetupFired  bool
	SkipReason  string // "oi_low" | "no_vol_spike" | "no_momentum" | "below_ema" | "spread" | "funding_too_negative" | "insufficient_candles" | "insufficient_history" | "passed"
	OIDeltaPct  float64
	VolumeRatio float64
	MomentumPct float64
	AboveEMA50  bool
	SpreadPct   float64
}

// Eval runs the five-condition setup detector. Order matters — early-return
// so the SkipReason field tells us which condition tripped. This is also the
// order we use when explaining "why did N skips happen today" in dashboards.
func Eval(cfg MomentumConfig, in MomentumInput) MomentumResult {
	res := MomentumResult{
		Symbol:     in.Symbol,
		OIDeltaPct: in.OIDeltaPct,
		SpreadPct:  in.Spread,
	}

	// 1) OI growth — must outpace threshold over the OI window.
	if in.OIDeltaPct < cfg.OIGrowthThresholdPct {
		res.SkipReason = "oi_low"
		return res
	}

	if cfg.VolumeSMAPeriod < 1 || len(in.Candles) < cfg.VolumeSMAPeriod+1 {
		res.SkipReason = "insufficient_candles"
		return res
	}

	// 2) Volume spike — last bar volume / SMA(prev N) ≥ multiplier.
	smaVol := smaOfVolume(in.Candles, cfg.VolumeSMAPeriod)
	last := in.Candles[len(in.Candles)-1]
	if smaVol > 0 {
		res.VolumeRatio = last.Volume / smaVol
	}
	if res.VolumeRatio < cfg.VolumeSpikeMultiplier {
		res.SkipReason = "no_vol_spike"
		return res
	}

	// 3) Momentum — Δ% over the momentum window.
	if cfg.MomentumWindowHours < 1 || len(in.Candles) <= cfg.MomentumWindowHours {
		res.SkipReason = "insufficient_history"
		return res
	}
	priceNow := last.Close
	priceThen := in.Candles[len(in.Candles)-1-cfg.MomentumWindowHours].Close
	if priceThen != 0 {
		res.MomentumPct = (priceNow/priceThen - 1) * 100
	}
	if res.MomentumPct < cfg.MomentumThresholdPct {
		res.SkipReason = "no_momentum"
		return res
	}

	// 4) Above EMA50 (or whatever EMAPeriod is set to).
	emaVal := emaCloses(in.Candles, cfg.EMAPeriod)
	res.AboveEMA50 = priceNow > emaVal
	if !res.AboveEMA50 {
		res.SkipReason = "below_ema"
		return res
	}

	// 5) Spread sanity — wide spreads → liquidity bad → skip.
	if in.Spread > cfg.MaxSpreadPct {
		res.SkipReason = "spread"
		return res
	}

	// Optional 6th gate — funding floor (some configs require non-deeply-negative funding).
	if cfg.MinFundingRatePct != nil && in.FundingRate < *cfg.MinFundingRatePct {
		res.SkipReason = "funding_too_negative"
		return res
	}

	res.SetupFired = true
	res.SkipReason = "passed"
	return res
}

// smaOfVolume returns the SMA of volume across the last `period` bars,
// EXCLUDING the latest bar (so the latest can be compared against the
// preceding average without self-reference).
func smaOfVolume(candles []Candle, period int) float64 {
	n := len(candles)
	if n < period+1 {
		return 0
	}
	var sum float64
	for i := n - period - 1; i < n-1; i++ {
		sum += candles[i].Volume
	}
	return sum / float64(period)
}

// emaCloses computes the EMA of close prices over `period`. We seed with the
// first close (rather than SMA) which is the standard "running EMA" form —
// fine for SHARK where EMA50 is a directional filter, not a precise level.
func emaCloses(candles []Candle, period int) float64 {
	if period < 1 || len(candles) < period {
		return 0
	}
	k := 2.0 / float64(period+1)
	val := candles[0].Close
	for i := 1; i < len(candles); i++ {
		val = candles[i].Close*k + val*(1-k)
	}
	return val
}
