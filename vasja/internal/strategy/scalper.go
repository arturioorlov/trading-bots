package strategy

import (
	"time"

	"vasja-xau/internal/config"
	"vasja-xau/internal/logger"
)

type ScalperSignal struct {
	Action       string
	Side         string
	PositionSide string
	EntryPrice   float64
	SLPrice      float64
	SLDistance   float64
	TP1Price     float64
	TP2Price     float64

	BBLower  float64
	BBMiddle float64
	BBUpper  float64
	BBW      float64
	RSI      float64
	StochRSI float64
	VolRatio float64
}

type ScalperState struct {
	cfg              config.Scalper
	priceScale       int
	closes           []float64
	candles          []Candle
	volumes          []float64
	tradesCount      int
	todayDate        string
	currentSession   string
	consecutiveStops int
}

func NewScalper(cfg config.Scalper, priceScale int) *ScalperState {
	if priceScale <= 0 {
		priceScale = 100
	}
	return &ScalperState{
		cfg:        cfg,
		priceScale: priceScale,
		closes:     make([]float64, 0, 200),
		candles:    make([]Candle, 0, 200),
		volumes:    make([]float64, 0, 200),
	}
}

func (s *ScalperState) WarmUp(candles []Candle) {
	s.candles = candles
	s.closes = make([]float64, len(candles))
	s.volumes = make([]float64, len(candles))
	for i, c := range candles {
		s.closes[i] = c.Close
		s.volumes[i] = c.Volume
	}
	bbReady := len(candles) >= s.cfg.BBPeriod
	stochReady := len(candles) >= s.cfg.RSIPeriod+s.cfg.StochRSIPeriod
	logger.Info("scalper: warmed up", map[string]interface{}{
		"candles":      len(candles),
		"bb_ready":     bbReady,
		"stoch_ready":  stochReady,
		"need_min":     s.cfg.RSIPeriod + s.cfg.StochRSIPeriod + s.cfg.StochRSIK,
	})
}

func (s *ScalperState) RecordStop() { s.consecutiveStops++ }

func (s *ScalperState) RecordWin() { s.consecutiveStops = 0 }

func (s *ScalperState) ConsecutiveStops() int { return s.consecutiveStops }

func (s *ScalperState) OnCandle(c Candle, now time.Time, spread float64, openPositions int) *ScalperSignal {
	today := now.Format("2006-01-02")
	if today != s.todayDate {
		s.todayDate = today
		s.tradesCount = 0
		s.consecutiveStops = 0
	}

	s.candles = append(s.candles, c)
	s.closes = append(s.closes, c.Close)
	s.volumes = append(s.volumes, c.Volume)
	if len(s.candles) > 500 {
		s.candles = s.candles[len(s.candles)-500:]
		s.closes = s.closes[len(s.closes)-500:]
		s.volumes = s.volumes[len(s.volumes)-500:]
	}

	if !s.inTradingSession(now) {
		return &ScalperSignal{Action: "none"}
	}

	if openPositions >= s.cfg.MaxConcurrentPos {
		return &ScalperSignal{Action: "none"}
	}

	if s.cfg.MaxConsecutiveStops > 0 && s.consecutiveStops >= s.cfg.MaxConsecutiveStops {
		logger.Info("scalper: daily kill switch active", map[string]interface{}{
			"consecutive_stops": s.consecutiveStops,
			"limit":             s.cfg.MaxConsecutiveStops,
		})
		return &ScalperSignal{Action: "none"}
	}

	spreadPips := int(spread * float64(s.priceScale))
	if spreadPips > s.cfg.SpreadMaxPips {
		return &ScalperSignal{Action: "none"}
	}

	minCandles := s.cfg.BBPeriod + 1
	stochNeeded := s.cfg.RSIPeriod + s.cfg.StochRSIPeriod + s.cfg.StochRSIK
	if stochNeeded > minCandles {
		minCandles = stochNeeded
	}
	if len(s.closes) < minCandles {
		return &ScalperSignal{Action: "none"}
	}

	bbLower, bbMiddle, bbUpper := BollingerBands(s.closes, s.cfg.BBPeriod, s.cfg.BBStdDev)
	if bbMiddle == 0 {
		return &ScalperSignal{Action: "none"}
	}
	bbw := (bbUpper - bbLower) / bbMiddle

	if s.cfg.BBWMax > 0 && bbw > s.cfg.BBWMax {
		logger.Info("scalper: regime not suitable, BBW too high", map[string]interface{}{
			"bbw": bbw, "max": s.cfg.BBWMax,
		})
		return &ScalperSignal{Action: "none"}
	}
	if s.cfg.BBWMin > 0 && bbw < s.cfg.BBWMin {
		return &ScalperSignal{Action: "none"}
	}

	rsi := RSI(s.closes, s.cfg.RSIPeriod)
	stochK, _ := StochRSI(s.closes, s.cfg.RSIPeriod, s.cfg.StochRSIPeriod, s.cfg.StochRSIK, s.cfg.StochRSID)

	volMA := SMA(s.volumes, s.cfg.VolumeMA)
	volRatio := 0.0
	if volMA > 0 {
		volRatio = c.Volume / volMA
	}

	if c.Low <= bbLower && rsi < s.cfg.RSILongMax && stochK < s.cfg.StochRSILongMax && volRatio > s.cfg.VolumeMultiplier {
		s.tradesCount++
		entry := c.Close
		sl := bbLower * (1 - s.cfg.StopDistancePct)
		slDist := entry - sl
		logger.Info("scalper: LONG signal", map[string]interface{}{
			"price":      entry,
			"bb_lower":   bbLower,
			"bb_middle":  bbMiddle,
			"bb_upper":   bbUpper,
			"bbw":        bbw,
			"rsi":        rsi,
			"stoch_rsi":  stochK,
			"vol_ratio":  volRatio,
			"sl":         sl,
			"sl_dist":    slDist,
		})
		return &ScalperSignal{
			Action:       "buy",
			Side:         "BUY",
			PositionSide: "LONG",
			EntryPrice:   entry,
			SLPrice:      sl,
			SLDistance:   slDist,
			TP1Price:     bbMiddle,
			TP2Price:     bbUpper,
			BBLower:      bbLower,
			BBMiddle:     bbMiddle,
			BBUpper:      bbUpper,
			BBW:          bbw,
			RSI:          rsi,
			StochRSI:     stochK,
			VolRatio:     volRatio,
		}
	}

	if c.High >= bbUpper && rsi > s.cfg.RSIShortMin && stochK > s.cfg.StochRSIShortMin && volRatio > s.cfg.VolumeMultiplier {
		s.tradesCount++
		entry := c.Close
		sl := bbUpper * (1 + s.cfg.StopDistancePct)
		slDist := sl - entry
		logger.Info("scalper: SHORT signal", map[string]interface{}{
			"price":      entry,
			"bb_lower":   bbLower,
			"bb_middle":  bbMiddle,
			"bb_upper":   bbUpper,
			"bbw":        bbw,
			"rsi":        rsi,
			"stoch_rsi":  stochK,
			"vol_ratio":  volRatio,
			"sl":         sl,
			"sl_dist":    slDist,
		})
		return &ScalperSignal{
			Action:       "sell",
			Side:         "SELL",
			PositionSide: "SHORT",
			EntryPrice:   entry,
			SLPrice:      sl,
			SLDistance:   slDist,
			TP1Price:     bbMiddle,
			TP2Price:     bbLower,
			BBLower:      bbLower,
			BBMiddle:     bbMiddle,
			BBUpper:      bbUpper,
			BBW:          bbw,
			RSI:          rsi,
			StochRSI:     stochK,
			VolRatio:     volRatio,
		}
	}

	return &ScalperSignal{Action: "none"}
}

func (s *ScalperState) inTradingSession(now time.Time) bool {
	h, m := now.Hour(), now.Minute()
	mins := h*60 + m

	sessions := s.cfg.GetTradingSessions()
	for _, sess := range sessions {
		start, _ := time.Parse("15:04", sess.StartUTC)
		end, _ := time.Parse("15:04", sess.EndUTC)
		startMins := start.Hour()*60 + start.Minute()
		endMins := end.Hour()*60 + end.Minute()

		if mins >= startMins && mins < endMins {
			if s.currentSession != sess.Name {
				s.currentSession = sess.Name
				logger.Info("scalper: entered session", map[string]interface{}{
					"session": sess.Name, "start": sess.StartUTC, "end": sess.EndUTC,
				})
			}
			return true
		}
	}
	return false
}

func (s *ScalperState) TradesToday() int { return s.tradesCount }
