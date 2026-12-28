package strategy

import (
	"fmt"
	"time"

	"example.com/trading-bots/momentum-legacy/internal/config"
	"example.com/trading-bots/momentum-legacy/internal/logger"
)

// BreakoutState tracks the Asian Range Breakout strategy state.
type BreakoutState struct {
	cfg          config.Breakout
	collecting   bool
	asianHigh    float64
	asianLow     float64
	tickCount    int
	ordersPlaced bool
	triggered    bool
	todayDate    string
}

type BreakoutSignal struct {
	Action    string  // "place_orders", "cancel_sell", "cancel_buy", "close_all", "none"
	BuyStop   float64 // price for buy stop order
	SellStop  float64 // price for sell stop order
	SL        float64 // stop-loss distance
	Direction string  // "LONG" or "SHORT" (after trigger)
	RangePips int
}

func NewBreakout(cfg config.Breakout) *BreakoutState {
	return &BreakoutState{cfg: cfg}
}

// OnTick processes each price tick for the breakout strategy.
func (b *BreakoutState) OnTick(mid float64, now time.Time) *BreakoutSignal {
	today := now.Format("2006-01-02")

	// Reset on new day
	if today != b.todayDate {
		b.todayDate = today
		b.collecting = false
		b.asianHigh = 0
		b.asianLow = 0
		b.tickCount = 0
		b.ordersPlaced = false
		b.triggered = false
	}

	h, m := now.Hour(), now.Minute()
	nowMins := h*60 + m

	rStartH, rStartM := b.cfg.RangeStart()
	rEndH, rEndM := b.cfg.RangeEnd()
	closeH, closeM := b.cfg.CloseTime()

	rangeStart := rStartH*60 + rStartM
	rangeEnd := rEndH*60 + rEndM
	closeTime := closeH*60 + closeM

	// Phase 1: Collect Asian range (03:00-06:00)
	if nowMins >= rangeStart && nowMins < rangeEnd {
		if !b.collecting {
			b.collecting = true
			b.asianHigh = mid
			b.asianLow = mid
			logger.Info("breakout: collecting Asian range", map[string]interface{}{
				"date": today, "price": mid,
			})
		}
		if mid > b.asianHigh {
			b.asianHigh = mid
		}
		if mid < b.asianLow {
			b.asianLow = mid
		}
		b.tickCount++
		return &BreakoutSignal{Action: "none"}
	}

	// Phase 2: Place orders at range end (06:00)
	if nowMins >= rangeEnd && !b.ordersPlaced && b.collecting {
		rangePips := int((b.asianHigh - b.asianLow) * 100) // $1 = 100 pips for gold
		if rangePips < b.cfg.MinRangePips || rangePips > b.cfg.MaxRangePips {
			logger.Info("breakout: range out of bounds, skipping", map[string]interface{}{
				"range_pips": rangePips, "min": b.cfg.MinRangePips, "max": b.cfg.MaxRangePips,
			})
			b.ordersPlaced = true
			return &BreakoutSignal{Action: "none"}
		}

		b.ordersPlaced = true
		buyStop := b.asianHigh + 0.10
		sellStop := b.asianLow - 0.10

		logger.Info("breakout: placing OCO orders", map[string]interface{}{
			"asian_high": b.asianHigh, "asian_low": b.asianLow,
			"buy_stop": buyStop, "sell_stop": sellStop,
			"range_pips": rangePips,
		})

		return &BreakoutSignal{
			Action:    "place_orders",
			BuyStop:   buyStop,
			SellStop:  sellStop,
			RangePips: rangePips,
		}
	}

	// Phase 4: Close all at end of day (19:00)
	if nowMins >= closeTime && b.ordersPlaced {
		b.ordersPlaced = false // prevent repeated signals
		return &BreakoutSignal{Action: "close_all"}
	}

	return &BreakoutSignal{Action: "none"}
}

// String returns a summary of current breakout state.
func (b *BreakoutState) String() string {
	return fmt.Sprintf("breakout[date=%s high=%.2f low=%.2f ticks=%d placed=%v triggered=%v]",
		b.todayDate, b.asianHigh, b.asianLow, b.tickCount, b.ordersPlaced, b.triggered)
}
