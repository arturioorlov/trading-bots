package strategy

import "time"

// PosMgrConfig is the SHARK phased-exit configuration. All time fields are
// hours; *Pct fields are signed % of entry price unless noted.
type PosMgrConfig struct {
	PreTP1BEMoveHours      int     // hours since open before we move SL→entry on weak MFE
	PreTP1MinMFEPct        float64 // if MFE below this at the BE-move moment, push SL to entry
	PreTP1HardTimeoutHours int     // pre-TP1 timeout — flat-close at this point
	PostTP1Timeout         *int    // optional post-TP1 timeout (nil = no timeout)
	PostTP2TrailingPct     float64 // trailing stop distance (% off peak) after TP2

	TP1Pct, TP2Pct, TP3Pct                float64
	TP1ClosePct, TP2ClosePct, TP3ClosePct int

	SLPct float64 // initial stop loss as % below entry
}

// Action is what DecideAction asks the scanner to do next on a single
// position. Type values: NONE | PARTIAL_CLOSE | FULL_CLOSE | MOVE_SL.
type Action struct {
	Type     string
	Stage    int     // for PARTIAL_CLOSE: 1, 2, 3
	ClosePct int     // for PARTIAL_CLOSE: % of orig qty
	Reason   string  // tp1|tp2|tp3|sl|be|timeout|trailing|manual
	NewSL    float64 // for MOVE_SL: the new stop price
}

// DecideAction inspects a position at currentPrice and returns the next
// action. Three TP stages encode the lifecycle:
//
//	stage 0 (pre-TP1)   — initial SL active. Hit TP1 → partial close + advance.
//	                       Or BE-move after PreTP1BEMoveHours if MFE is weak.
//	                       Or hard timeout at PreTP1HardTimeoutHours.
//	stage 1 (post-TP1)  — SL is at entry (BE). Hit TP2 → partial close.
//	                       Or BE breach → flat close.
//	stage 2 (post-TP2)  — trailing stop on remaining 20%. Hit TP3 → close.
//	                       Or trailing stop hit → close at trail level.
//
// Idempotency notes: PARTIAL_CLOSE/MOVE_SL are issued each tick they're true,
// scanner's job is to dedupe by tracking state. The returned Action is pure.
func DecideAction(cfg PosMgrConfig, pos OpenPosition, currentPrice float64) Action {
	tp1 := pos.EntryPrice * (1 + cfg.TP1Pct/100)
	tp2 := pos.EntryPrice * (1 + cfg.TP2Pct/100)
	tp3 := pos.EntryPrice * (1 + cfg.TP3Pct/100)
	sl := pos.EntryPrice * (1 - cfg.SLPct/100)

	heldHours := int((time.Now().Unix() - pos.OpenedAt) / 3600)

	switch pos.TPStage {
	case 0: // pre-TP1
		if currentPrice <= sl {
			return Action{Type: "FULL_CLOSE", Reason: "sl"}
		}
		if currentPrice >= tp1 {
			return Action{Type: "PARTIAL_CLOSE", Stage: 1, ClosePct: cfg.TP1ClosePct, Reason: "tp1"}
		}
		if cfg.PreTP1HardTimeoutHours > 0 && heldHours >= cfg.PreTP1HardTimeoutHours {
			return Action{Type: "FULL_CLOSE", Reason: "timeout"}
		}
		// BE-move: after the BE move window, if MFE remains weak, ratchet SL up to entry.
		if cfg.PreTP1BEMoveHours > 0 && heldHours >= cfg.PreTP1BEMoveHours {
			mfePct := 0.0
			if pos.EntryPrice > 0 {
				mfePct = (pos.PeakPrice - pos.EntryPrice) / pos.EntryPrice * 100
			}
			if mfePct < cfg.PreTP1MinMFEPct && sl < pos.EntryPrice && currentPrice > pos.EntryPrice {
				return Action{Type: "MOVE_SL", NewSL: pos.EntryPrice, Reason: "be"}
			}
		}
		return Action{Type: "NONE"}

	case 1: // post-TP1, pre-TP2
		if currentPrice >= tp2 {
			return Action{Type: "PARTIAL_CLOSE", Stage: 2, ClosePct: cfg.TP2ClosePct, Reason: "tp2"}
		}
		// SL is at entry (set after TP1 close); price breach → flat close.
		if currentPrice <= pos.EntryPrice {
			return Action{Type: "FULL_CLOSE", Reason: "be"}
		}
		// Optional post-TP1 timeout — close out if it stalls.
		if cfg.PostTP1Timeout != nil && *cfg.PostTP1Timeout > 0 && heldHours >= *cfg.PostTP1Timeout {
			return Action{Type: "FULL_CLOSE", Reason: "timeout"}
		}
		return Action{Type: "NONE"}

	case 2: // post-TP2 — trailing on the remaining ~20%
		if currentPrice >= tp3 {
			return Action{Type: "FULL_CLOSE", Reason: "tp3"}
		}
		trailingSL := pos.PeakPrice * (1 - cfg.PostTP2TrailingPct/100)
		// Floor the trail at entry — never give back into a loss.
		if trailingSL < pos.EntryPrice {
			trailingSL = pos.EntryPrice
		}
		if currentPrice <= trailingSL {
			return Action{Type: "FULL_CLOSE", Reason: "trailing"}
		}
		return Action{Type: "NONE"}
	}

	return Action{Type: "NONE"}
}
