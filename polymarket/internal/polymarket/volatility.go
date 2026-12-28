package polymarket

import (
	"math"
	"sync"
)

// VolatilityTracker calculates rolling volatility from price observations
type VolatilityTracker struct {
	mu      sync.Mutex
	prices  []float64
	maxSize int
}

// NewVolatilityTracker creates a tracker with a rolling window
func NewVolatilityTracker(windowSize int) *VolatilityTracker {
	return &VolatilityTracker{
		prices:  make([]float64, 0, windowSize),
		maxSize: windowSize,
	}
}

// AddPrice records a new price observation
func (v *VolatilityTracker) AddPrice(price float64) {
	v.mu.Lock()
	defer v.mu.Unlock()

	v.prices = append(v.prices, price)
	if len(v.prices) > v.maxSize {
		v.prices = v.prices[1:]
	}
}

// Volatility returns the standard deviation of returns (annualized-ish)
func (v *VolatilityTracker) Volatility() float64 {
	v.mu.Lock()
	defer v.mu.Unlock()

	if len(v.prices) < 3 {
		return 0 // Not enough data
	}

	// Calculate returns
	returns := make([]float64, len(v.prices)-1)
	for i := 1; i < len(v.prices); i++ {
		if v.prices[i-1] > 0 {
			returns[i-1] = (v.prices[i] - v.prices[i-1]) / v.prices[i-1]
		}
	}

	// Mean
	sum := 0.0
	for _, r := range returns {
		sum += r
	}
	mean := sum / float64(len(returns))

	// Variance
	varSum := 0.0
	for _, r := range returns {
		diff := r - mean
		varSum += diff * diff
	}
	variance := varSum / float64(len(returns))

	return math.Sqrt(variance)
}

// DynamicSpread calculates optimal spread based on volatility
// Low vol → tight spread (more fills), High vol → wide spread (protection)
func (v *VolatilityTracker) DynamicSpread(baseSpread, minSpread, maxSpread float64) float64 {
	vol := v.Volatility()

	if vol == 0 {
		return baseSpread
	}

	// Scale spread with volatility
	// vol < 0.005 → use minSpread (calm market)
	// vol > 0.02 → use maxSpread (volatile market)
	// Linear interpolation between
	scaleFactor := vol / 0.015 // Normalize around 1.5% vol
	if scaleFactor < 0.5 {
		scaleFactor = 0.5
	}
	if scaleFactor > 2.0 {
		scaleFactor = 2.0
	}

	spread := baseSpread * scaleFactor

	if spread < minSpread {
		spread = minSpread
	}
	if spread > maxSpread {
		spread = maxSpread
	}

	return spread
}

// Count returns the number of price observations
func (v *VolatilityTracker) Count() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.prices)
}
