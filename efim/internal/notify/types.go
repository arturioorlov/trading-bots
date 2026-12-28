// Package notify ships the Telegram client used by the SHARK scanner to
// surface trade-lifecycle events to the user. The concrete event structs
// live in `internal/strategy` (so the scanner can reference them without a
// dep cycle); this file re-exports them as type aliases so external callers
// can write `notify.TradeOpenedEvent{...}` interchangeably.
//
// Phase 3 dep direction (per plan task 20 Option B):
//

//	     ▲
//	scanner.Notifier
//
// `notify.Telegram` implements `strategy.Notifier`. The scanner sees the
// interface; main.go constructs the concrete impl.
package notify

import "example.com/trading-bots/momentum/internal/strategy"

// Event type aliases — re-export the canonical structs for convenience.
type (
	TradeOpenedEvent     = strategy.TradeOpenedEvent
	TPHitEvent           = strategy.TPHitEvent
	BEMoveEvent          = strategy.BEMoveEvent
	TradeClosedEvent     = strategy.TradeClosedEvent
	RiskStateChangeEvent = strategy.RiskStateChangeEvent
	DailySummaryEvent    = strategy.DailySummaryEvent
)
