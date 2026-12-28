package strategy

import (
	"petya-breakout/internal/config"
	"petya-breakout/internal/logger"
)

type PositionAction struct {
	Action      string
	CloseQty    float64
	NewSL       float64
	NewTPStage  int
	TradeID     int64
}

type PositionManager struct {
	cfg config.PositionManager
}

func NewPositionManager(cfg config.PositionManager) *PositionManager {
	return &PositionManager{cfg: cfg}
}

type ManagedTrade struct {
	ID           int64
	Side         string
	EntryPrice   float64
	Quantity     float64
	OrigQuantity float64
	SLPrice      float64
	ATR          float64
	TPStage      int
}

func (pm *PositionManager) Check(trade ManagedTrade, currentPrice float64) *PositionAction {
	if trade.TPStage >= 3 {
		return &PositionAction{Action: "none"}
	}

	atr := trade.ATR
	if atr == 0 {
		return &PositionAction{Action: "none"}
	}

	isLong := trade.Side == "LONG"

	tp1 := trade.EntryPrice + atr*pm.cfg.TP1ATRMult
	tp2 := trade.EntryPrice + atr*pm.cfg.TP2ATRMult
	tp3 := trade.EntryPrice + atr*pm.cfg.TP3ATRMult
	if !isLong {
		tp1 = trade.EntryPrice - atr*pm.cfg.TP1ATRMult
		tp2 = trade.EntryPrice - atr*pm.cfg.TP2ATRMult
		tp3 = trade.EntryPrice - atr*pm.cfg.TP3ATRMult
	}

	if trade.TPStage < 3 {
		hit := (isLong && currentPrice >= tp3) || (!isLong && currentPrice <= tp3)
		if hit {
			closeQty := trade.Quantity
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

	if trade.TPStage < 2 {
		hit := (isLong && currentPrice >= tp2) || (!isLong && currentPrice <= tp2)
		if hit {
			closeQty := trade.OrigQuantity * float64(pm.cfg.TP2ClosePct) / 100
			newSL := tp1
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

	if trade.TPStage < 1 {
		hit := (isLong && currentPrice >= tp1) || (!isLong && currentPrice <= tp1)
		if hit {
			closeQty := trade.OrigQuantity * float64(pm.cfg.TP1ClosePct) / 100
			newSL := trade.EntryPrice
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
