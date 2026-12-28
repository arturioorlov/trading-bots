package strategy

import (
	"time"

	"petya-breakout/internal/config"
	"petya-breakout/internal/logger"
)

type ScalperSignal struct {
	Action       string
	Side         string
	PositionSide string
	EntryPrice   float64
	SLPrice      float64
	SLDistance   float64
	ATR          float64
	EMAFast      float64
	EMASlow      float64
	RSI          float64
}

type ScalperState struct {
	cfg          config.Scalper
	closes       []float64
	candles      []Candle
	tradesCount  int
	todayDate    string
}

func NewScalper(cfg config.Scalper) *ScalperState {
	return &ScalperState{
		cfg:    cfg,
		closes: make([]float64, 0, 200),
		candles: make([]Candle, 0, 200),
	}
}

func (s *ScalperState) WarmUp(candles []Candle) {
	s.candles = candles
	s.closes = make([]float64, len(candles))
	for i, c := range candles {
		s.closes[i] = c.Close
	}
	logger.Info("scalper: warmed up", map[string]interface{}{
		"candles": len(candles),
		"ema_fast_ready": len(candles) >= s.cfg.EMAFast,
		"ema_slow_ready": len(candles) >= s.cfg.EMASlow,
	})
}

func (s *ScalperState) OnCandle(c Candle, now time.Time, spread float64, openPositions int) *ScalperSignal {
	today := now.Format("2006-01-02")
	if today != s.todayDate {
		s.todayDate = today
		s.tradesCount = 0
	}

	s.candles = append(s.candles, c)
	s.closes = append(s.closes, c.Close)

	if len(s.candles) > 500 {
		s.candles = s.candles[len(s.candles)-500:]
		s.closes = s.closes[len(s.closes)-500:]
	}

	if !s.inTradingSession(now) {
		return &ScalperSignal{Action: "none"}
	}

	if s.tradesCount >= s.cfg.MaxTradesPerSession {
		return &ScalperSignal{Action: "none"}
	}
	if openPositions >= s.cfg.MaxConcurrentPos {
		return &ScalperSignal{Action: "none"}
	}

	spreadPips := int(spread * 100)
	if spreadPips > s.cfg.SpreadMaxPips {
		return &ScalperSignal{Action: "none"}
	}

	if len(s.closes) < s.cfg.EMASlow+1 {
		return &ScalperSignal{Action: "none"}
	}

	emaFast := EMA(s.closes, s.cfg.EMAFast)
	emaSlow := EMA(s.closes, s.cfg.EMASlow)
	rsi := RSI(s.closes, s.cfg.RSIPeriod)
	atr := ATR(s.candles, s.cfg.ATRPeriod)

	if atr == 0 {
		return &ScalperSignal{Action: "none"}
	}

	price := c.Close
	slDist := atr * s.cfg.SLATRMultiplier

	if emaFast > emaSlow {
		pullbackDown := (emaFast - price) / emaFast
		pullbackUp := (price - emaFast) / emaFast
		if pullbackDown <= 0.005 && pullbackUp <= 0.0015 {
			if rsi < 50 && rsi > float64(s.cfg.RSIOversold) {
				s.tradesCount++
				logger.Info("scalper: LONG signal", map[string]interface{}{
					"price": price, "ema20": emaFast, "ema50": emaSlow,
					"rsi": rsi, "atr": atr, "sl_dist": slDist,
				})
				return &ScalperSignal{
					Action:       "buy",
					Side:         "BUY",
					PositionSide: "LONG",
					EntryPrice:   price,
					SLPrice:      price - slDist,
					SLDistance:    slDist,
					ATR:          atr,
					EMAFast:      emaFast,
					EMASlow:      emaSlow,
					RSI:          rsi,
				}
			}
		}
	}

	if emaFast < emaSlow {
		pullbackUp := (price - emaFast) / emaFast
		pullbackDown := (emaFast - price) / emaFast
		if pullbackUp <= 0.005 && pullbackDown <= 0.0015 {
			if rsi > 50 && rsi < float64(s.cfg.RSIOverbought) {
				s.tradesCount++
				logger.Info("scalper: SHORT signal", map[string]interface{}{
					"price": price, "ema20": emaFast, "ema50": emaSlow,
					"rsi": rsi, "atr": atr, "sl_dist": slDist,
				})
				return &ScalperSignal{
					Action:       "sell",
					Side:         "SELL",
					PositionSide: "SHORT",
					EntryPrice:   price,
					SLPrice:      price + slDist,
					SLDistance:    slDist,
					ATR:          atr,
					EMAFast:      emaFast,
					EMASlow:      emaSlow,
					RSI:          rsi,
				}
			}
		}
	}

	return &ScalperSignal{Action: "none"}
}

func (s *ScalperState) inTradingSession(now time.Time) bool {
	h, m := now.Hour(), now.Minute()
	mins := h*60 + m

	lStart, _ := time.Parse("15:04", s.cfg.Sessions.LondonStartUTC)
	lEnd, _ := time.Parse("15:04", s.cfg.Sessions.LondonEndUTC)

	startMins := lStart.Hour()*60 + lStart.Minute()
	endMins := lEnd.Hour()*60 + lEnd.Minute()

	return mins >= startMins && mins < endMins
}

func (s *ScalperState) TradesToday() int {
	return s.tradesCount
}
