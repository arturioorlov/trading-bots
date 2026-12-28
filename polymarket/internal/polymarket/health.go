package polymarket

import (
	"sync"
	"time"

	"example.com/trading-bots/polymarket/internal/logger"
)

// APIHealth tracks API availability and distinguishes outages from strategy errors
type APIHealth struct {
	mu                sync.RWMutex
	consecutiveErrors int
	lastSuccess       time.Time
	lastError         time.Time
	lastErrorMsg      string
	isDown            bool
	downSince         time.Time
	totalErrors       int
	totalRequests     int
	log               *logger.Logger
}

// NewAPIHealth creates an API health tracker
func NewAPIHealth(log *logger.Logger) *APIHealth {
	return &APIHealth{
		lastSuccess: time.Now(),
		log:         log,
	}
}

// RecordSuccess records a successful API call
func (h *APIHealth) RecordSuccess() {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.totalRequests++
	h.consecutiveErrors = 0
	h.lastSuccess = time.Now()

	if h.isDown {
		h.isDown = false
		downtime := time.Since(h.downSince)
		h.log.Info("✅ API recovered after %v downtime", downtime)
	}
}

// RecordError records a failed API call
func (h *APIHealth) RecordError(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.totalRequests++
	h.totalErrors++
	h.consecutiveErrors++
	h.lastError = time.Now()
	h.lastErrorMsg = err.Error()

	// Mark as down after 5 consecutive errors
	if h.consecutiveErrors >= 5 && !h.isDown {
		h.isDown = true
		h.downSince = time.Now()
		h.log.Error("🔴 API appears DOWN — %d consecutive errors: %v", h.consecutiveErrors, err)
	}
}

// IsHealthy returns true if API is responding
func (h *APIHealth) IsHealthy() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return !h.isDown
}

// IsDown returns true if API is unresponsive
func (h *APIHealth) IsDown() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.isDown
}

// ShouldSkipTrading returns true if we should not trade
// (API is down — this is NOT a strategy problem, don't trigger circuit breaker)
func (h *APIHealth) ShouldSkipTrading() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.isDown
}

// ConsecutiveErrors returns the current error streak
func (h *APIHealth) ConsecutiveErrors() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.consecutiveErrors
}

// ErrorRate returns the overall error rate
func (h *APIHealth) ErrorRate() float64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.totalRequests == 0 {
		return 0
	}
	return float64(h.totalErrors) / float64(h.totalRequests)
}

// Status returns a human-readable status string
func (h *APIHealth) Status() string {
	h.mu.RLock()
	defer h.mu.RUnlock()

	if h.isDown {
		return "DOWN (since " + h.downSince.Format("15:04:05") + ")"
	}
	return "OK"
}
