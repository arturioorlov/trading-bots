// Package apiguard provides in-memory client protection without network access.
package apiguard

import "sync"

type APIHealth struct {
	mu                sync.RWMutex
	consecutiveErrors int
	failureLimit      int
	isDown            bool
	totalErrors       int
	totalRequests     int
}

// NewAPIHealth panics for a nonpositive failure limit.
func NewAPIHealth(failureLimit int) *APIHealth {
	if failureLimit < 1 {
		panic("failureLimit must be positive")
	}
	return &APIHealth{failureLimit: failureLimit}
}

func (h *APIHealth) RecordSuccess() {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.totalRequests++
	h.consecutiveErrors = 0
	h.isDown = false
}

// RecordError records a failure without retaining a provider message.
func (h *APIHealth) RecordError() {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.totalRequests++
	h.totalErrors++
	h.consecutiveErrors++

	if h.consecutiveErrors >= h.failureLimit {
		h.isDown = true
	}
}

func (h *APIHealth) IsHealthy() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return !h.isDown
}

func (h *APIHealth) IsDown() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.isDown
}

func (h *APIHealth) ConsecutiveErrors() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.consecutiveErrors
}

func (h *APIHealth) ErrorRate() float64 {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.totalRequests == 0 {
		return 0
	}
	return float64(h.totalErrors) / float64(h.totalRequests)
}
