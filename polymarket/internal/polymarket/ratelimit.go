package polymarket

import (
	"context"
	"sync"
	"time"

	"example.com/trading-bots/polymarket/internal/logger"
)

// RateLimiter implements token bucket rate limiting with backoff
type RateLimiter struct {
	mu           sync.Mutex
	tokens       float64
	maxTokens    float64
	refillRate   float64 // tokens per second
	lastRefill   time.Time
	backoffUntil time.Time
	backoffCount int
	log          *logger.Logger
}

// NewRateLimiter creates a rate limiter
// maxRPS: maximum requests per second
func NewRateLimiter(maxRPS float64, burst int, log *logger.Logger) *RateLimiter {
	return &RateLimiter{
		tokens:     float64(burst),
		maxTokens:  float64(burst),
		refillRate: maxRPS,
		lastRefill: time.Now(),
		log:        log,
	}
}

// Wait blocks until a token is available or context is cancelled
func (rl *RateLimiter) Wait(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		rl.mu.Lock()

		// Check backoff
		if time.Now().Before(rl.backoffUntil) {
			wait := time.Until(rl.backoffUntil)
			rl.mu.Unlock()
			rl.log.Debug("rate limit backoff: waiting %v", wait)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
				continue
			}
		}

		// Refill tokens
		now := time.Now()
		elapsed := now.Sub(rl.lastRefill).Seconds()
		rl.tokens += elapsed * rl.refillRate
		if rl.tokens > rl.maxTokens {
			rl.tokens = rl.maxTokens
		}
		rl.lastRefill = now

		// Try to consume
		if rl.tokens >= 1.0 {
			rl.tokens -= 1.0
			rl.mu.Unlock()
			return nil
		}

		// Wait for refill
		waitTime := time.Duration((1.0 - rl.tokens) / rl.refillRate * float64(time.Second))
		rl.mu.Unlock()

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(waitTime):
		}
	}
}

// RecordHTTP429 triggers exponential backoff
func (rl *RateLimiter) RecordHTTP429() {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	rl.backoffCount++
	backoff := time.Duration(1<<rl.backoffCount) * time.Second
	if backoff > 60*time.Second {
		backoff = 60 * time.Second
	}
	rl.backoffUntil = time.Now().Add(backoff)
	rl.tokens = 0

	rl.log.Warn("429 rate limited — backing off %v (count: %d)", backoff, rl.backoffCount)
}

// RecordSuccess resets backoff counter on successful request
func (rl *RateLimiter) RecordSuccess() {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if rl.backoffCount > 0 {
		rl.backoffCount = 0
	}
}
