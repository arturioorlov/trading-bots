package strategy

import (
	"example.com/trading-bots/momentum-legacy/internal/config"
	"example.com/trading-bots/momentum-legacy/internal/logger"
)

// PositionAction is what the position manager wants to do.
type PositionAction struct {
	Action     string  // "partial_close", "move_sl", "full_close", "none"
	CloseQty   float64 // quantity to close
	NewSL      float64 // new SL price after partial close
	NewTPStage int     // updated TP stage
	TradeID    int64
}

// PositionManager handles partial close and trailing SL.
type PositionManager struct {
	cfg config.PositionManager
}

func NewPositionManager(cfg config.PositionManager) *PositionManager {
	return &PositionManager{cfg: cfg}
}

// Trade represents the minimal trade info needed for position management.
type ManagedTrade struct {
	ID           int64
	Side         string // "LONG" or "SHORT"
	EntryPrice   float64
	Quantity     float64 // remaining quantity
	OrigQuantity float64
	SLPrice      float64
	ATR          float64 // ATR at entry time
	TPStage      int     // 0, 1, 2, 3
}

// Check evaluates if any TP level was hit for a trade.
func (pm *PositionManager) Check(trade ManagedTrade, currentPrice float64) *PositionAction {
	if trade.TPStage >= 3 {
		return &PositionAction{Action: "none"}
	}

	atr := trade.ATR
	if atr == 0 {
		return &PositionAction{Action: "none"}
	}

	isLong := trade.Side == "LONG"

	// Calculate TP prices
	tp1 := trade.EntryPrice + atr*pm.cfg.TP1ATRMult
	tp2 := trade.EntryPrice + atr*pm.cfg.TP2ATRMult
	tp3 := trade.EntryPrice + atr*pm.cfg.TP3ATRMult
	if !isLong {
		tp1 = trade.EntryPrice - atr*pm.cfg.TP1ATRMult
		tp2 = trade.EntryPrice - atr*pm.cfg.TP2ATRMult
		tp3 = trade.EntryPrice - atr*pm.cfg.TP3ATRMult
	}

	// Check TP3 first (highest priority)
	if trade.TPStage < 3 {
		hit := (isLong && currentPrice >= tp3) || (!isLong && currentPrice <= tp3)
		if hit {
			closeQty := trade.Quantity // close everything remaining
			logger.Info("position_manager: TP3 hit — closing remaining", map[string]interface{}{
				"trade_id": trade.ID, "price": currentPrice, "tp3": tp3,
				"close_qty": closeQty,
			})
			return &PositionAction{
				Action:     "full_close",
				CloseQty:   closeQty,
				NewTPStage: 3,
				TradeID:    trade.ID,
			}
		}
	}

	// Check TP2
	if trade.TPStage < 2 {
		hit := (isLong && currentPrice >= tp2) || (!isLong && currentPrice <= tp2)
		if hit {
			closeQty := trade.OrigQuantity * float64(pm.cfg.TP2ClosePct) / 100
			newSL := tp1 // move SL to TP1 level
			logger.Info("position_manager: TP2 hit — partial close 30%", map[string]interface{}{
				"trade_id": trade.ID, "price": currentPrice, "tp2": tp2,
				"close_qty": closeQty, "new_sl": newSL,
			})
			return &PositionAction{
				Action:     "partial_close",
				CloseQty:   closeQty,
				NewSL:      newSL,
				NewTPStage: 2,
				TradeID:    trade.ID,
			}
		}
	}

	// Check TP1
	if trade.TPStage < 1 {
		hit := (isLong && currentPrice >= tp1) || (!isLong && currentPrice <= tp1)
		if hit {
			closeQty := trade.OrigQuantity * float64(pm.cfg.TP1ClosePct) / 100
			newSL := trade.EntryPrice // move SL to breakeven
			logger.Info("position_manager: TP1 hit — partial close 30%, SL → breakeven", map[string]interface{}{
				"trade_id": trade.ID, "price": currentPrice, "tp1": tp1,
				"close_qty": closeQty, "new_sl": newSL,
			})
			return &PositionAction{
				Action:     "partial_close",
				CloseQty:   closeQty,
				NewSL:      newSL,
				NewTPStage: 1,
				TradeID:    trade.ID,
			}
		}
	}

	return &PositionAction{Action: "none"}
}
