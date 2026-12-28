package strategy

import (
	"context"
	"time"

	"xauusd-bot/internal/db"
	"xauusd-bot/internal/logger"
	"xauusd-bot/internal/saxo"
)

type Cleaner struct {
	client  *saxo.Client
	db      *db.DB
	log     *logger.Logger
	timeMin time.Duration
}

func NewCleaner(client *saxo.Client, database *db.DB, log *logger.Logger) *Cleaner {
	return &Cleaner{
		client:  client,
		db:      database,
		log:     log,
		timeMin: 30 * time.Minute,
	}
}

func (c *Cleaner) RunOnce(ctx context.Context) (canceled int, orphans int, err error) {
	uic := c.client.GetUIC()

	knownSL, dbErr := c.db.GetOpenSLOrderIDs(ctx)
	if dbErr != nil {
		return 0, 0, dbErr
	}

	orders, oErr := c.client.GetWorkingStops(ctx, uic)
	if oErr != nil {
		return 0, 0, oErr
	}

	now := time.Now().UTC()

	for _, o := range orders {
		if _, isKnown := knownSL[o.OrderID]; isKnown {
			continue
		}
		if now.Sub(o.OrderTime) < c.timeMin {
			continue
		}
		recheck, rcErr := c.db.GetOpenSLOrderIDs(ctx)
		if rcErr != nil {
			c.log.Warn("cleanup: recheck DB failed: %v — skipping order %s", rcErr, o.OrderID)
			continue
		}
		if tID, found := recheck[o.OrderID]; found {
			c.log.Info("🧹 cleanup aborted for order=%s: now belongs to trade #%d", o.OrderID, tID)
			continue
		}

		if cErr := c.client.CancelOrder(ctx, o.OrderID); cErr != nil {
			c.log.Warn("cleanup: cancel order %s failed: %v", o.OrderID, cErr)
			continue
		}
		c.log.Info("🧹 ghost stop canceled: order=%s @ $%.2f age=%s",
			o.OrderID, o.Price, now.Sub(o.OrderTime).Round(time.Second))
		canceled++
	}

	positions, pErr := c.client.GetParsedPositions(ctx)
	if pErr == nil {
		dbTrades, _ := c.db.GetOpenTrades(ctx)
		known := make(map[string]int64)
		for _, t := range dbTrades {
			if t.SaxoPositionID != nil && *t.SaxoPositionID != "" {
				known[*t.SaxoPositionID] = t.ID
			}
		}
		for _, p := range positions {
			if p.UIC != uic {
				continue
			}
			if _, ok := known[p.PositionID]; ok {
				continue
			}
			c.log.Warn("⚠️ orphan position detected: pos=%s uic=%d amt=%.0f open=$%.2f (no DB trade — investigate)",
				p.PositionID, p.UIC, p.Amount, p.OpenPrice)
			orphans++
		}
	}

	return canceled, orphans, nil
}
