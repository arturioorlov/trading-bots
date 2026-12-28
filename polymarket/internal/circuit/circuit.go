package circuit

import (
	"context"
	"fmt"
	"sync"
	"time"

	"example.com/trading-bots/polymarket/internal/config"
	"example.com/trading-bots/polymarket/internal/db"
	"example.com/trading-bots/polymarket/internal/logger"
)

// State represents the circuit breaker state
type State int

const (
	Closed   State = iota // Normal operation
	Open                  // Tripped — no trading
	HalfOpen              // Cooldown expired, testing
)

var stateNames = map[State]string{
	Closed:   "closed",
	Open:     "open",
	HalfOpen: "half-open",
}

// Breaker monitors trading health and trips on violations
type Breaker struct {
	mu         sync.RWMutex
	botName    string
	cfg        config.CircuitBreakerConfig
	state      State
	trippedAt  time.Time
	errorCount int
	totalCount int
	db         *db.DB
	log        *logger.Logger
	onTrip     func() // callback when circuit trips
}

// New creates a new circuit breaker
func New(botName string, cfg config.CircuitBreakerConfig, database *db.DB, log *logger.Logger) *Breaker {
	return &Breaker{
		botName: botName,
		cfg:     cfg,
		state:   Closed,
		db:      database,
		log:     log,
	}
}

// OnTrip sets a callback for when the breaker trips
func (b *Breaker) OnTrip(fn func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onTrip = fn
}

// IsAllowed checks if trading is allowed
func (b *Breaker) IsAllowed() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if b.state == Closed {
		return true
	}

	if b.state == Open && time.Since(b.trippedAt) > time.Duration(b.cfg.CooldownSeconds)*time.Second {
		return true // Will transition to HalfOpen on next check
	}

	return false
}

// State returns the current state name
func (b *Breaker) StateName() string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return stateNames[b.state]
}

// RecordSuccess records a successful operation
func (b *Breaker) RecordSuccess() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.totalCount++

	if b.state == HalfOpen {
		b.state = Closed
		b.errorCount = 0
		b.totalCount = 0
		b.log.Info("circuit breaker closed — back to normal")
	}
}

// RecordError records a failed operation
func (b *Breaker) RecordError() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.errorCount++
	b.totalCount++

	if b.totalCount > 10 {
		rate := float64(b.errorCount) / float64(b.totalCount)
		if rate > b.cfg.MaxErrorRate {
			b.trip("error_rate", fmt.Sprintf("%.2f > %.2f", rate, b.cfg.MaxErrorRate))
		}
	}
}

// CheckDailyLoss checks if daily loss exceeds limit
func (b *Breaker) CheckDailyLoss(ctx context.Context) error {
	pnl, err := b.db.GetDailyPnL(ctx, b.botName)
	if err != nil {
		return err
	}

	if pnl < 0 && -pnl > b.cfg.MaxDailyLoss {
		b.mu.Lock()
		b.trip("max_loss", fmt.Sprintf("daily loss $%.2f > $%.2f limit", -pnl, b.cfg.MaxDailyLoss))
		b.mu.Unlock()
	}
	return nil
}

// CheckWalletBalance checks if balance is above minimum
func (b *Breaker) CheckWalletBalance(balance float64) {
	if balance < b.cfg.MinWalletBalance {
		b.mu.Lock()
		b.trip("balance_low", fmt.Sprintf("$%.2f < $%.2f minimum", balance, b.cfg.MinWalletBalance))
		b.mu.Unlock()
	}
}

// trip opens the circuit breaker (must hold mu lock)
func (b *Breaker) trip(triggerType, triggerValue string) {
	if b.state == Open {
		return // Already tripped
	}

	b.state = Open
	b.trippedAt = time.Now()

	b.log.Error("🚨 CIRCUIT BREAKER TRIPPED: %s — %s", triggerType, triggerValue)

	// Log to DB
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = b.db.InsertCircuitEvent(ctx, b.botName, triggerType, triggerValue, "stop", "automatic circuit breaker")

	if b.onTrip != nil {
		go b.onTrip()
	}
}

// Reset manually resets the circuit breaker
func (b *Breaker) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.state = Closed
	b.errorCount = 0
	b.totalCount = 0
	b.log.Info("circuit breaker manually reset")
}
