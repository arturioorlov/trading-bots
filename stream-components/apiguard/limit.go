package apiguard

import (
	"context"
	"math"
	"sync"
	"time"
)

type RateLimiter struct {
	mu           sync.Mutex
	tokens       float64
	maxTokens    float64
	refillRate   float64
	lastRefill   time.Time
	backoffUntil time.Time
	backoffCount int
}

// NewRateLimiter starts full. It panics unless the burst is positive and the
// finite refill rate falls in [1e-6, 1e9] requests per second.
func NewRateLimiter(maxRPS float64, burst int) *RateLimiter {
	if math.IsNaN(maxRPS) || math.IsInf(maxRPS, 0) || maxRPS < 1e-6 || maxRPS > 1e9 || burst < 1 {
		panic("invalid refill rate or burst")
	}
	return &RateLimiter{
		tokens:     float64(burst),
		maxTokens:  float64(burst),
		refillRate: maxRPS,
		lastRefill: time.Now(),
	}
}

// Wait reserves a token or returns the context error.
func (rl *RateLimiter) Wait(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		rl.mu.Lock()

		if time.Now().Before(rl.backoffUntil) {
			wait := time.Until(rl.backoffUntil)
			rl.mu.Unlock()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
				continue
			}
		}

		now := time.Now()
		elapsed := now.Sub(rl.lastRefill).Seconds()
		rl.tokens += elapsed * rl.refillRate
		if rl.tokens > rl.maxTokens {
			rl.tokens = rl.maxTokens
		}
		rl.lastRefill = now

		if rl.tokens >= 1.0 {
			rl.tokens -= 1.0
			rl.mu.Unlock()
			return nil
		}

		waitTime := time.Duration(math.Ceil((1.0 - rl.tokens) / rl.refillRate * float64(time.Second)))
		rl.mu.Unlock()

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(waitTime):
		}
	}
}

// RecordHTTP429 pauses admission for 1, 2, 4, ... up to 64 seconds.
func (rl *RateLimiter) RecordHTTP429() {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	// Saturate before shifting so a long outage cannot wrap the duration.
	if rl.backoffCount < 7 {
		rl.backoffCount++
	}
	backoff := time.Second << (rl.backoffCount - 1)
	rl.backoffUntil = time.Now().Add(backoff)
	rl.tokens = 0
}

func (rl *RateLimiter) RecordSuccess() {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if rl.backoffCount > 0 {
		rl.backoffCount = 0
	}
}
