package strategy

import (
	"context"
	"fmt"
	"time"

	"xauusd-bot/internal/config"
	"xauusd-bot/internal/db"
	"xauusd-bot/internal/logger"
	"xauusd-bot/internal/saxo"
)

var _ = config.SaxoConfig{}

type PositionManager struct {
	client    *saxo.Client
	db        *db.DB
	log       *logger.Logger
	cfg       PositionManagerConfig
	cooldowns map[int64]time.Time
}

type PositionManagerConfig struct {
	TP1Multiplier float64
	TP2Multiplier float64
	TP3Multiplier float64
	TP1ClosePct   float64
	TP2ClosePct   float64
}

func DefaultPositionManagerConfig() PositionManagerConfig {
	return PositionManagerConfig{
		TP1Multiplier: 1.0,
		TP2Multiplier: 1.5,
		TP3Multiplier: 2.5,
		TP1ClosePct:   0.30,
		TP2ClosePct:   0.30,
	}
}

func NewPositionManager(client *saxo.Client, database *db.DB, log *logger.Logger) *PositionManager {
	return &PositionManager{
		client:    client,
		db:        database,
		log:       log,
		cfg:       DefaultPositionManagerConfig(),
		cooldowns: make(map[int64]time.Time),
	}
}

func (pm *PositionManager) ManagePositions(ctx context.Context, currentBid, currentAsk, currentMid float64) {
	trades, err := pm.db.GetOpenTrades(ctx)
	if err != nil {
		return
	}

	saxoPositions, _ := pm.client.GetParsedPositions(ctx)

	for _, t := range trades {
		if t.SaxoPositionID == nil || *t.SaxoPositionID == "" {
			for _, p := range saxoPositions {
				if p.UIC == pm.client.GetUIC() && p.BuySell == t.Direction {
					posID := p.PositionID
					t.SaxoPositionID = &posID
					_ = pm.db.UpdateTradePositionID(ctx, t.ID, posID)
					pm.log.Info("🔗 Linked trade #%d to Saxo position %s", t.ID, posID)
					break
				}
			}
			if t.SaxoPositionID == nil || *t.SaxoPositionID == "" {
				continue
			}
		}

		meta, err := pm.db.GetTradeMetadata(ctx, t.ID)
		if err != nil || meta == nil {
			continue
		}

		atr := meta.EntryATR
		if atr <= 0 {
			continue
		}

		entryPrice := t.EntryPrice
		direction := t.Direction

		var tp1, tp2, tp3 float64
		if direction == "Buy" {
			tp1 = entryPrice + atr*pm.cfg.TP1Multiplier
			tp2 = entryPrice + atr*pm.cfg.TP2Multiplier
			tp3 = entryPrice + atr*pm.cfg.TP3Multiplier
		} else {
			tp1 = entryPrice - atr*pm.cfg.TP1Multiplier
			tp2 = entryPrice - atr*pm.cfg.TP2Multiplier
			tp3 = entryPrice - atr*pm.cfg.TP3Multiplier
		}

		stage := meta.TPStage

		if cooldownUntil, ok := pm.cooldowns[t.ID]; ok && time.Now().Before(cooldownUntil) {
			continue
		}

		priceInProfit := func(target float64) bool {
			if direction == "Buy" {
				return currentMid >= target
			}
			return currentMid <= target
		}

		if stage == 0 && priceInProfit(tp1) {
			closeAmount := t.Amount * pm.cfg.TP1ClosePct
			if closeAmount < 1 {
				closeAmount = 1
			}

			pm.log.Info("🎯 TP1 HIT: trade #%d %s, closing %.0f oz (30%%), SL → breakeven",
				t.ID, direction, closeAmount)

			if err := pm.partialClose(ctx, t, closeAmount, currentMid); err != nil {
				pm.log.Error("TP1 partial close: %v", err)
				pm.cooldowns[t.ID] = time.Now().Add(30 * time.Second)
				continue
			}

			time.Sleep(3 * time.Second)

			if err := pm.moveSL(ctx, t, entryPrice); err != nil {
				pm.log.Error("TP1 move SL: %v", err)
				pm.cooldowns[t.ID] = time.Now().Add(30 * time.Second)
			}

			_ = pm.db.SetTradeTPStage(ctx, t.ID, 1)
			pnl := closeAmount * atr * pm.cfg.TP1Multiplier
			pm.log.Info("🎯 TP1 DONE: closed %.0f oz @ $%.2f, pnl≈$%.0f, SL=breakeven ($%.2f)",
				closeAmount, currentMid, pnl, entryPrice)

		} else if stage == 1 && priceInProfit(tp2) {
			remainingAmount := t.Amount * (1 - pm.cfg.TP1ClosePct)
			closeAmount := t.Amount * pm.cfg.TP2ClosePct
			if closeAmount < 1 {
				closeAmount = 1
			}
			if closeAmount > remainingAmount {
				closeAmount = remainingAmount
			}

			pm.log.Info("🎯 TP2 HIT: trade #%d %s, closing %.0f oz (30%%), SL → TP1",
				t.ID, direction, closeAmount)

			if err := pm.partialClose(ctx, t, closeAmount, currentMid); err != nil {
				pm.log.Error("TP2 partial close: %v", err)
				pm.cooldowns[t.ID] = time.Now().Add(30 * time.Second)
				continue
			}

			time.Sleep(3 * time.Second)

			if err := pm.moveSL(ctx, t, tp1); err != nil {
				pm.log.Error("TP2 move SL: %v", err)
				pm.cooldowns[t.ID] = time.Now().Add(30 * time.Second)
			}

			_ = pm.db.SetTradeTPStage(ctx, t.ID, 2)
			pm.log.Info("🎯 TP2 DONE: closed %.0f oz @ $%.2f, SL=$%.2f (was breakeven)",
				closeAmount, currentMid, tp1)

		} else if stage == 2 && priceInProfit(tp3) {
			actualOnBroker := 0.0
			posFound := false
			fresh, fposErr := pm.client.GetParsedPositions(ctx)
			if fposErr == nil {
				for _, p := range fresh {
					if p.PositionID == *t.SaxoPositionID {
						actualOnBroker = p.Amount
						posFound = true
						break
					}
				}
			}

			if !posFound || actualOnBroker == 0 {
				pm.log.Info("🎯 TP3: trade #%d position %s already 0 oz on broker, closing DB",
					t.ID, *t.SaxoPositionID)
				_ = pm.db.CloseTrade(ctx, t.ID, currentMid, 0)
				_ = pm.db.SetTradeTPStage(ctx, t.ID, 3)
				go ReconcileClosePnL(pm.client, pm.db, pm.log, t.ID, t.SaxoPositionID, 0)
				continue
			}

			pm.log.Info("🎯 TP3 HIT: trade #%d %s, broker has %.0f oz, closing market",
				t.ID, direction, actualOnBroker)

			if err := pm.partialClose(ctx, t, actualOnBroker, currentMid); err != nil {
				pm.log.Error("TP3 partial close: %v", err)
				pm.cooldowns[t.ID] = time.Now().Add(30 * time.Second)
				continue
			}

			time.Sleep(5 * time.Second)
			verify, vErr := pm.client.GetParsedPositions(ctx)
			stillOpen := 0.0
			if vErr == nil {
				for _, p := range verify {
					if p.PositionID == *t.SaxoPositionID {
						stillOpen = p.Amount
						break
					}
				}
			}
			if stillOpen > 0 {
				pm.log.Error("🚨 TP3 close UNCONFIRMED: trade #%d position %s still has %.0f oz on broker after market sell — will retry next tick",
					t.ID, *t.SaxoPositionID, stillOpen)
				pm.cooldowns[t.ID] = time.Now().Add(30 * time.Second)
				continue
			}

			var fallbackPnL float64
			if direction == "Buy" {
				fallbackPnL = (currentMid - entryPrice) * actualOnBroker
			} else {
				fallbackPnL = (entryPrice - currentMid) * actualOnBroker
			}
			_ = pm.db.CloseTrade(ctx, t.ID, currentMid, fallbackPnL)
			_ = pm.db.SetTradeTPStage(ctx, t.ID, 3)
			pm.log.Info("✅ TP3 DONE: trade #%d FULLY CLOSED on broker @ $%.2f, fallback pnl≈$%.0f (reconciler will overwrite with real)",
				t.ID, currentMid, fallbackPnL)
			go ReconcileClosePnL(pm.client, pm.db, pm.log, t.ID, t.SaxoPositionID, fallbackPnL)
		}
	}
}

func (pm *PositionManager) partialClose(ctx context.Context, t db.Trade, amount float64, currentPrice float64) error {
	if t.SaxoPositionID == nil || *t.SaxoPositionID == "" {
		return fmt.Errorf("no position ID")
	}

	closeSide := "Sell"
	if t.Direction == "Sell" {
		closeSide = "Buy"
	}

	order := saxo.OrderRequest{
		AccountKey: pm.client.GetAccountKey(),
		UIC:        pm.client.GetUIC(),
		AssetType:  pm.client.GetAssetType(),
		BuySell:    closeSide,
		Amount:     amount,
		OrderType:  "Market",
		OrderDuration: saxo.OrderDuration{DurationType: "DayOrder"},
		ExternalRef: fmt.Sprintf("partial-tp-%d-%d", t.ID, time.Now().Unix()),
	}

	_, err := pm.client.PlaceOrder(ctx, order)
	return err
}

func (pm *PositionManager) moveSL(ctx context.Context, t db.Trade, newSLPrice float64) error {
	if t.SaxoPositionID == nil || *t.SaxoPositionID == "" {
		return fmt.Errorf("no position ID")
	}

	if t.SLOrderID != nil && *t.SLOrderID != "" {
		if err := pm.client.CancelOrder(ctx, *t.SLOrderID); err != nil {
			pm.log.Warn("moveSL: cancel old SL %s failed (likely already triggered): %v",
				*t.SLOrderID, err)
		} else {
			pm.log.Info("moveSL: cancelled old SL %s for trade #%d", *t.SLOrderID, t.ID)
		}
	} else {
		pm.log.Warn("moveSL: trade #%d has no sl_order_id in DB — cannot cancel previous SL deterministically", t.ID)
	}

	positions, err := pm.client.GetParsedPositions(ctx)
	if err != nil {
		return fmt.Errorf("get positions: %w", err)
	}
	var posAmount float64
	for _, p := range positions {
		if p.PositionID == *t.SaxoPositionID {
			posAmount = p.Amount
			break
		}
	}
	if posAmount <= 0 {
		return fmt.Errorf("position %s not found on Saxo (cannot place new SL)", *t.SaxoPositionID)
	}

	newOrderID, err := pm.client.PlaceSLTP(ctx, t.Direction, posAmount, "Stop", newSLPrice, *t.SaxoPositionID)
	if err != nil {
		return fmt.Errorf("place new SL: %w", err)
	}

	if err := pm.db.SetTradeSLOrderID(ctx, t.ID, newOrderID); err != nil {
		pm.log.Warn("moveSL: persist new SL OrderId %s for trade #%d failed: %v",
			newOrderID, t.ID, err)
	}
	pm.log.Info("moveSL: placed new SL %s @ $%.2f for trade #%d (%.0f oz)",
		newOrderID, newSLPrice, t.ID, posAmount)
	return nil
}
