package strategy

import (
	"vasja-xau/internal/config"
	"vasja-xau/internal/logger"
)

type PositionAction struct {
	Action     string
	CloseQty   float64
	NewSL      float64
	NewTPStage int
	TradeID    int64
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
	TP1Price     float64
	TP2Price     float64
	TPStage      int
}

func (pm *PositionManager) Check(trade ManagedTrade, currentPrice float64) *PositionAction {
	if trade.TPStage >= 2 {
		return &PositionAction{Action: "none"}
	}
	if trade.TP1Price == 0 || trade.TP2Price == 0 {
		return &PositionAction{Action: "none"}
	}

	isLong := trade.Side == "LONG"

	if trade.TPStage < 2 {
		hit := (isLong && currentPrice >= trade.TP2Price) || (!isLong && currentPrice <= trade.TP2Price)
		if hit {
			logger.Info("position_manager: TP2 hit — closing remaining", map[string]interface{}{
				"trade_id": trade.ID, "price": currentPrice, "tp2": trade.TP2Price,
				"close_qty": trade.Quantity,
			})
			return &PositionAction{
				Action:     "full_close",
				CloseQty:   trade.Quantity,
				NewTPStage: 2,
				TradeID:    trade.ID,
			}
		}
	}

	if trade.TPStage < 1 {
		hit := (isLong && currentPrice >= trade.TP1Price) || (!isLong && currentPrice <= trade.TP1Price)
		if hit {
			closePct := pm.cfg.TP1ClosePct
			if closePct <= 0 {
				closePct = 50
			}
			closeQty := trade.OrigQuantity * float64(closePct) / 100
			newSL := trade.EntryPrice
			logger.Info("position_manager: TP1 hit — partial close, SL → breakeven", map[string]interface{}{
				"trade_id":   trade.ID,
				"price":      currentPrice,
				"tp1":        trade.TP1Price,
				"close_qty":  closeQty,
				"close_pct":  closePct,
				"new_sl":     newSL,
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
