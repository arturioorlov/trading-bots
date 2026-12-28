package strategy

import (
	"context"
	"math"
	"fmt"
	"time"

	"xauusd-bot/internal/config"
	"xauusd-bot/internal/db"
	"xauusd-bot/internal/logger"
	"xauusd-bot/internal/saxo"
)

type BreakoutStrategy struct {
	cfg    config.BreakoutConfig
	risk   config.RiskConfig
	saxoCfg config.SaxoConfig
	client *saxo.Client
	db     *db.DB
	log    *logger.Logger

	asianHigh     float64
	asianLow      float64
	rangeSet      bool
	tradedToday   bool
	pendingBuyID  string
	pendingSellID string
	currentDate   string
}

func NewBreakoutStrategy(cfg config.BreakoutConfig, risk config.RiskConfig, saxoCfg config.SaxoConfig,
	client *saxo.Client, database *db.DB, log *logger.Logger) *BreakoutStrategy {
	return &BreakoutStrategy{
		cfg: cfg, risk: risk, saxoCfg: saxoCfg,
		client: client, db: database, log: log,
	}
}

func (b *BreakoutStrategy) Name() string { return "breakout" }

func (b *BreakoutStrategy) Tick(ctx context.Context, bid, ask, mid float64, now time.Time) error {
	utcNow := now.UTC()
	today := utcNow.Format("2006-01-02")
	hour := utcNow.Hour()
	minute := utcNow.Minute()
	timeStr := fmt.Sprintf("%02d:%02d", hour, minute)

	if today != b.currentDate {
		b.resetDay(today)
	}

	if timeStr >= b.cfg.RangeStartUTC && timeStr < b.cfg.RangeEndUTC {
		if !b.rangeSet || mid > b.asianHigh {
			b.asianHigh = mid
		}
		if !b.rangeSet || mid < b.asianLow {
			b.asianLow = mid
		}
		b.rangeSet = true
		return nil
	}

	if timeStr >= b.cfg.RangeEndUTC && b.rangeSet && !b.tradedToday && b.pendingBuyID == "" && b.pendingSellID == "" {
		err := b.placeBreakoutOrders(ctx, now)
		if err != nil {
			b.log.Error("breakout: failed to place orders, skipping today: %v", err)
			b.tradedToday = true
		}
		return err
	}

	if b.pendingBuyID != "" || b.pendingSellID != "" {
		if err := b.checkFills(ctx); err != nil {
			b.log.Error("breakout: check fills: %v", err)
		}
	}

	if timeStr >= b.cfg.CloseTimeUTC {
		if !b.tradedToday {
			b.cancelPendingOrders(ctx)
		} else {
			return b.closeOpenPosition(ctx)
		}
	}

	return nil
}

func (b *BreakoutStrategy) placeBreakoutOrders(ctx context.Context, now time.Time) error {
	hasOpen, openID, hoErr := b.db.HasOpenXAUTrade(ctx)
	if hoErr != nil {
		b.log.Error("breakout: HasOpenXAUTrade: %v", hoErr)
	}
	if hasOpen {
		b.log.Info("⏸️ BREAKOUT blocked: existing trade #%d still open — skipping today", openID)
		b.tradedToday = true
		return nil
	}

	asianRange := b.asianHigh - b.asianLow

	rangePips := asianRange * 100
	if rangePips < float64(b.cfg.MinRangePips) {
		b.log.Info("🔕 breakout: range %.0f pips < min %d — skipping today", rangePips, b.cfg.MinRangePips)
		b.tradedToday = true
		return nil
	}
	if rangePips > float64(b.cfg.MaxRangePips) {
		b.log.Info("🔕 breakout: range %.0f pips > max %d — skipping today", rangePips, b.cfg.MaxRangePips)
		b.tradedToday = true
		return nil
	}

	balance, err := b.client.GetBalance(ctx)
	if err != nil {
		b.log.Error("breakout: get balance: %v", err)
		return err
	}
	riskAmount := balance * (b.cfg.RiskPct / 100.0)
	slDistance := asianRange * b.cfg.SLATRMultiplier
	if slDistance <= 0 {
		slDistance = asianRange
	}
	positionOz := math.Floor(riskAmount / slDistance)
	if positionOz > b.risk.MaxPositionOz {
		positionOz = b.risk.MaxPositionOz
	}
	if positionOz < 1 {
		positionOz = 1
	}

	b.log.Info("🎯 breakout: asian range $%.2f - $%.2f (%.0f pips), size=%.0f oz, risk=$%.0f",
		b.asianLow, b.asianHigh, rangePips, positionOz, riskAmount)

	buyOrder := saxo.OrderRequest{
		AccountKey: b.saxoCfg.AccountKey,
		UIC:        b.saxoCfg.UIC,
		AssetType:  b.saxoCfg.AssetType,
		BuySell:    "Buy",
		Amount:     positionOz,
		OrderType:  "Stop",
		OrderPrice: saxo.RoundToTick(b.asianHigh + 0.10),
		OrderDuration: saxo.OrderDuration{DurationType: "DayOrder"},
		ExternalRef: fmt.Sprintf("breakout-buy-%s", now.Format("20060102")),
	}
	buyID, err := b.client.PlaceOrder(ctx, buyOrder)
	if err != nil {
		b.log.Error("breakout: place buy stop: %v", err)
		return err
	}
	b.pendingBuyID = buyID

	time.Sleep(2 * time.Second)

	sellOrder := saxo.OrderRequest{
		AccountKey: b.saxoCfg.AccountKey,
		UIC:        b.saxoCfg.UIC,
		AssetType:  b.saxoCfg.AssetType,
		BuySell:    "Sell",
		Amount:     positionOz,
		OrderType:  "Stop",
		OrderPrice: saxo.RoundToTick(b.asianLow - 0.10),
		OrderDuration: saxo.OrderDuration{DurationType: "DayOrder"},
		ExternalRef: fmt.Sprintf("breakout-sell-%s", now.Format("20060102")),
	}
	sellID, err := b.client.PlaceOrder(ctx, sellOrder)
	if err != nil {
		b.log.Error("breakout: place sell stop: %v", err)
		_ = b.client.CancelOrder(ctx, buyID)
		b.pendingBuyID = ""
		return err
	}
	b.pendingSellID = sellID

	_ = b.db.SaveDailySession(ctx, b.currentDate, b.asianHigh, b.asianLow, asianRange, "", "")

	b.log.Info("📊 breakout: Buy Stop @ $%.2f, Sell Stop @ $%.2f placed", b.asianHigh+0.10, b.asianLow-0.10)
	return nil
}

func (b *BreakoutStrategy) checkFills(ctx context.Context) error {
	positions, err := b.client.GetParsedPositions(ctx)
	if err != nil {
		return err
	}

	for _, p := range positions {
		if p.UIC != b.saxoCfg.UIC {
			continue
		}

		b.tradedToday = true
		direction := p.BuySell

		if direction == "Buy" && b.pendingSellID != "" {
			_ = b.client.CancelOrder(ctx, b.pendingSellID)
			b.log.Info("📊 breakout: BUY filled, cancelled sell stop")
			b.pendingSellID = ""
		} else if direction == "Sell" && b.pendingBuyID != "" {
			_ = b.client.CancelOrder(ctx, b.pendingBuyID)
			b.log.Info("📊 breakout: SELL filled, cancelled buy stop")
			b.pendingBuyID = ""
		}
		b.pendingBuyID = ""
		b.pendingSellID = ""

		slDistance := (b.asianHigh - b.asianLow) * b.cfg.SLATRMultiplier
		var slPrice float64
		if direction == "Buy" {
			slPrice = p.OpenPrice - slDistance
		} else {
			slPrice = p.OpenPrice + slDistance
		}

		slOrderID, slErr := b.client.PlaceSLTP(ctx, direction, p.Amount, "Stop", slPrice, p.PositionID)
		if slErr != nil {
			b.log.Error("breakout: place SL: %v", slErr)
		} else {
			b.log.Info("📊 breakout SL placed: order=%s @ $%.2f", slOrderID, slPrice)
		}

		if hasOpen, openID, _ := b.db.HasOpenXAUTrade(ctx); hasOpen {
			b.log.Error("🚨 BREAKOUT race: existing trade #%d opened mid-flight, emergency-closing breakout fill", openID)
			closeSide := "Sell"
			if direction == "Sell" {
				closeSide = "Buy"
			}
			closeOrder := saxo.OrderRequest{
				AccountKey:    b.saxoCfg.AccountKey,
				UIC:           b.saxoCfg.UIC,
				AssetType:     b.saxoCfg.AssetType,
				BuySell:       closeSide,
				Amount:        p.Amount,
				OrderType:     "Market",
				OrderDuration: saxo.OrderDuration{DurationType: "DayOrder"},
				ExternalRef:   fmt.Sprintf("breakout-race-close-%s", time.Now().UTC().Format("20060102150405")),
			}
			_, _ = b.client.PlaceOrder(ctx, closeOrder)
			if slOrderID != "" {
				_ = b.client.CancelOrder(ctx, slOrderID)
			}
			return nil
		}

		tradeID, dbErr := b.db.OpenTrade(ctx, "breakout", direction, p.OpenPrice, p.Amount, slPrice, "")
		if dbErr != nil {
			b.log.Error("breakout: record trade: %v", dbErr)
		} else {
			_ = b.db.UpdateTradePositionID(ctx, tradeID, p.PositionID)
			if slOrderID != "" {
				_ = b.db.SetTradeSLOrderID(ctx, tradeID, slOrderID)
			}
			entryATR := (b.asianHigh - b.asianLow) * b.cfg.SLATRMultiplier
			meta := &db.TradeMetadata{EntryATR: entryATR, TPStage: 0}
			_ = b.db.SetTradeMetadata(ctx, tradeID, meta)
			b.log.Info("📊 breakout: saved entry_atr=$%.2f for trade #%d (range=$%.2f × SL_mult=%.2f)",
				entryATR, tradeID, b.asianHigh-b.asianLow, b.cfg.SLATRMultiplier)
		}

		b.log.Info("📊 BREAKOUT %s: %.0f oz @ $%.2f, SL=$%.2f, pos=%s",
			direction, p.Amount, p.OpenPrice, slPrice, p.PositionID)
		return nil
	}

	return nil
}

func (b *BreakoutStrategy) cancelPendingOrders(ctx context.Context) {
	if b.pendingBuyID != "" {
		if err := b.client.CancelOrder(ctx, b.pendingBuyID); err != nil {
			b.log.Error("breakout: cancel buy: %v", err)
		}
		b.pendingBuyID = ""
	}
	if b.pendingSellID != "" {
		if err := b.client.CancelOrder(ctx, b.pendingSellID); err != nil {
			b.log.Error("breakout: cancel sell: %v", err)
		}
		b.pendingSellID = ""
	}
}

func (b *BreakoutStrategy) closeOpenPosition(ctx context.Context) error {
	trades, err := b.db.GetOpenTrades(ctx)
	if err != nil {
		return err
	}
	for _, t := range trades {
		if t.Strategy != "breakout" {
			continue
		}

		if t.SaxoPositionID != nil && *t.SaxoPositionID != "" {
			_ = b.client.DeleteOrdersForPosition(ctx, *t.SaxoPositionID)
		}

		if t.SaxoPositionID != nil && *t.SaxoPositionID != "" {
			err := b.client.ClosePosition(ctx, *t.SaxoPositionID, t.Direction, t.Amount)
			if err != nil {
				b.log.Error("breakout: close position %d: %v", t.ID, err)
				continue
			}
		} else {
			closeOrder := saxo.OrderRequest{
				AccountKey: b.saxoCfg.AccountKey,
				UIC:        b.saxoCfg.UIC,
				AssetType:  b.saxoCfg.AssetType,
				BuySell:    func() string { if t.Direction == "Sell" { return "Buy" }; return "Sell" }(),
				Amount:     t.Amount,
				OrderType:  "Market",
				OrderDuration: saxo.OrderDuration{DurationType: "DayOrder"},
				ExternalRef: fmt.Sprintf("breakout-close-%d", t.ID),
			}
			_, err := b.client.PlaceOrder(ctx, closeOrder)
			if err != nil {
				b.log.Error("breakout: close position %d: %v", t.ID, err)
				continue
			}
		}

		quote, _ := b.client.GetQuote(ctx)
		if quote != nil {
			var pnl float64
			if t.Direction == "Buy" {
				pnl = (quote.Mid - t.EntryPrice) * t.Amount
			} else {
				pnl = (t.EntryPrice - quote.Mid) * t.Amount
			}
			_ = b.db.CloseTrade(ctx, t.ID, quote.Mid, pnl)
			b.log.Info("📊 breakout CLOSED: %s @ $%.2f → $%.2f, fallback pnl=$%.2f (reconciler will overwrite)",
				t.Direction, t.EntryPrice, quote.Mid, pnl)
			go ReconcileClosePnL(b.client, b.db, b.log, t.ID, t.SaxoPositionID, pnl)
		}
	}
	return nil
}

func (b *BreakoutStrategy) resetDay(today string) {
	b.currentDate = today
	b.asianHigh = 0
	b.asianLow = 999999
	b.rangeSet = false
	b.tradedToday = false
	b.pendingBuyID = ""
	b.pendingSellID = ""
	b.log.Info("🌅 breakout: new trading day %s", today)
}
