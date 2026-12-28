package strategy

import (
	"math"
	"time"
)

// EMA calculates Exponential Moving Average from a price series.
// Returns the EMA value for the last element.
// Requires at least `period` values for seed (SMA).
func EMA(prices []float64, period int) float64 {
	if len(prices) < period {
		return 0
	}
	k := 2.0 / float64(period+1)
	// Seed with SMA
	sum := 0.0
	for i := 0; i < period; i++ {
		sum += prices[i]
	}
	ema := sum / float64(period)

	for i := period; i < len(prices); i++ {
		ema = prices[i]*k + ema*(1-k)
	}
	return ema
}

// EMASeries calculates EMA for every point (after warmup).
// Returns a slice of len(prices) with 0s for warmup period.
func EMASeries(prices []float64, period int) []float64 {
	result := make([]float64, len(prices))
	if len(prices) < period {
		return result
	}
	k := 2.0 / float64(period+1)

	sum := 0.0
	for i := 0; i < period; i++ {
		sum += prices[i]
	}
	ema := sum / float64(period)
	result[period-1] = ema

	for i := period; i < len(prices); i++ {
		ema = prices[i]*k + ema*(1-k)
		result[i] = ema
	}
	return result
}

// RSI calculates the Relative Strength Index.
// Returns 0 if insufficient data.
func RSI(prices []float64, period int) float64 {
	if len(prices) <= period {
		return 0
	}

	var gains, losses float64
	// Initial average
	for i := 1; i <= period; i++ {
		change := prices[i] - prices[i-1]
		if change > 0 {
			gains += change
		} else {
			losses -= change
		}
	}
	avgGain := gains / float64(period)
	avgLoss := losses / float64(period)

	// Smoothed
	for i := period + 1; i < len(prices); i++ {
		change := prices[i] - prices[i-1]
		if change > 0 {
			avgGain = (avgGain*float64(period-1) + change) / float64(period)
			avgLoss = (avgLoss * float64(period-1)) / float64(period)
		} else {
			avgGain = (avgGain * float64(period-1)) / float64(period)
			avgLoss = (avgLoss*float64(period-1) - change) / float64(period)
		}
	}

	if avgLoss == 0 {
		return 100
	}
	rs := avgGain / avgLoss
	return 100 - (100 / (1 + rs))
}

// Candle holds OHLCV data shared across strategies.
//

// momentum/scanner code can reuse the same struct as ATR/scalper code.
// Existing legacy callers use named-field literals
// (e.g. Candle{Open: x, High: y, Low: z, Close: w}) and are unaffected.
type Candle struct {
	OpenTime time.Time
	Open     float64
	High     float64
	Low      float64
	Close    float64
	Volume   float64
}

// ATR calculates Average True Range from candles.
func ATR(candles []Candle, period int) float64 {
	if len(candles) <= period {
		return 0
	}

	trs := make([]float64, 0, len(candles)-1)
	for i := 1; i < len(candles); i++ {
		tr := math.Max(
			candles[i].High-candles[i].Low,
			math.Max(
				math.Abs(candles[i].High-candles[i-1].Close),
				math.Abs(candles[i].Low-candles[i-1].Close),
			),
		)
		trs = append(trs, tr)
	}

	if len(trs) < period {
		return 0
	}

	// Initial ATR = simple average
	sum := 0.0
	for i := 0; i < period; i++ {
		sum += trs[i]
	}
	atr := sum / float64(period)

	// Smoothed
	for i := period; i < len(trs); i++ {
		atr = (atr*float64(period-1) + trs[i]) / float64(period)
	}
	return atr
}

// SMA calculates Simple Moving Average.
func SMA(prices []float64, period int) float64 {
	if len(prices) < period {
		return 0
	}
	sum := 0.0
	for i := len(prices) - period; i < len(prices); i++ {
		sum += prices[i]
	}
	return sum / float64(period)
}
