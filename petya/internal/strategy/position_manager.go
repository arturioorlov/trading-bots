package strategy

import (
	"petya-xau/internal/config"
	"petya-xau/internal/logger"
)

type PositionAction struct {
	Action     string
	CloseQty   float64
	NewSL      float64
	NewTPStage int
	TradeID    int64
	Reason     string
}

type ManagedTrade struct {
	ID                 int64
	Side               string
	EntryPrice         float64
	Quantity           float64
	OrigQuantity       float64
	SLPrice            float64
	TP1Price           float64
	TP2Price           float64
	TPStage            int
	AnchorAVWAP        float64
	H4ClosesPastAVWAP  int
}

type PositionManager struct {
	cfg config.PositionManager
}

func NewPositionManager(cfg config.PositionManager) *PositionManager {
	return &PositionManager{cfg: cfg}
}

func (pm *PositionManager) Check(t ManagedTrade, currentPrice float64) *PositionAction {
	if t.TPStage >= 2 {
		return &PositionAction{Action: "none"}
	}

	if t.H4ClosesPastAVWAP >= 2 {
		logger.Info("position_manager: kill switch — 2 H4 closes past aVWAP", map[string]interface{}{
			"trade_id":     t.ID,
			"anchor_avwap": t.AnchorAVWAP,
			"current":      currentPrice,
		})
		return &PositionAction{
			Action:   "kill_switch",
			CloseQty: t.Quantity,
			TradeID:  t.ID,
			Reason:   "2 H4 closes past anchor aVWAP",
		}
	}

	isLong := t.Side == "LONG"

	if t.TPStage == 1 && t.TP2Price > 0 {
		hit := (isLong && currentPrice >= t.TP2Price) ||
			(!isLong && currentPrice <= t.TP2Price)
		if hit {
			logger.Info("position_manager: TP2 hit — full close remaining", map[string]interface{}{
				"trade_id":  t.ID,
				"price":     currentPrice,
				"tp2":       t.TP2Price,
				"close_qty": t.Quantity,
			})
			return &PositionAction{
				Action:     "full_close",
				CloseQty:   t.Quantity,
				NewTPStage: 2,
				TradeID:    t.ID,
			}
		}
	}

	if t.TPStage == 0 && t.TP1Price > 0 {
		hit := (isLong && currentPrice >= t.TP1Price) ||
			(!isLong && currentPrice <= t.TP1Price)
		if hit {
			pct := pm.cfg.TP1ClosePct
			if pct <= 0 {
				pct = 50
			}
			closeQty := t.OrigQuantity * float64(pct) / 100.0
			feeBuffer := t.EntryPrice * 0.001
			newSL := t.EntryPrice + feeBuffer
			if !isLong {
				newSL = t.EntryPrice - feeBuffer
			}
			logger.Info("position_manager: TP1 hit — partial close + SL→entry+fees", map[string]interface{}{
				"trade_id":  t.ID,
				"price":     currentPrice,
				"tp1":       t.TP1Price,
				"close_qty": closeQty,
				"new_sl":    newSL,
			})
			return &PositionAction{
				Action:     "partial_close",
				CloseQty:   closeQty,
				NewSL:      newSL,
				NewTPStage: 1,
				TradeID:    t.ID,
			}
		}
	}

	return &PositionAction{Action: "none"}
}
