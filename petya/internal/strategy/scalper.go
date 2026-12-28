package strategy

import (
	"sync"
	"time"

	"petya-xau/internal/config"
	"petya-xau/internal/logger"
)

type Signal struct {
	Action       string
	Side         string
	PositionSide string
	EntryPrice   float64
	SLPrice      float64
	TP1Price     float64
	TP2Price     float64

	Anchor          *Anchor
	AVWAPAtEntry    float64
	ConfluenceCount int
	H1RSI           float64
	Reason          string
}

type AVWAPState struct {
	cfg config.Strategy

	mu      sync.RWMutex
	anchors []*Anchor

	rsiMu sync.RWMutex
	rsiH1 float64

	stopMu           sync.Mutex
	consecutiveStops int
	lastStopDate     string

	h4Volumes []float64
}

func NewAVWAP(cfg config.Strategy) *AVWAPState {
	return &AVWAPState{
		cfg:       cfg,
		h4Volumes: make([]float64, 0, 200),
	}
}

func (s *AVWAPState) Anchors() []*Anchor {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Anchor, len(s.anchors))
	copy(out, s.anchors)
	return out
}

func (s *AVWAPState) SetAnchors(a []*Anchor) {
	s.mu.Lock()
	s.anchors = a
	s.mu.Unlock()
}

func (s *AVWAPState) UpdateH1RSI(rsi float64) {
	s.rsiMu.Lock()
	s.rsiH1 = rsi
	s.rsiMu.Unlock()
}

func (s *AVWAPState) GetH1RSI() float64 {
	s.rsiMu.RLock()
	defer s.rsiMu.RUnlock()
	return s.rsiH1
}

func (s *AVWAPState) AppendH4Volume(v float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.h4Volumes = append(s.h4Volumes, v)
	maxLen := s.cfg.VolumeMAPeriod * 5
	if maxLen < 100 {
		maxLen = 100
	}
	if len(s.h4Volumes) > maxLen {
		s.h4Volumes = s.h4Volumes[len(s.h4Volumes)-maxLen:]
	}
}

func (s *AVWAPState) volumeMA() float64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	period := s.cfg.VolumeMAPeriod
	if period <= 0 {
		period = 20
	}
	if len(s.h4Volumes) <= period {
		return 0
	}
	tail := s.h4Volumes[len(s.h4Volumes)-period-1 : len(s.h4Volumes)-1]
	sum := 0.0
	for _, v := range tail {
		sum += v
	}
	return sum / float64(period)
}

func (s *AVWAPState) UpdateAnchorsWithBar(bar OHLCV, idx int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.anchors {
		a.UpdateWithBar(bar, idx)
	}
}

func (s *AVWAPState) RecordStop() {
	s.stopMu.Lock()
	defer s.stopMu.Unlock()
	today := time.Now().UTC().Format("2006-01-02")
	if today != s.lastStopDate {
		s.consecutiveStops = 0
		s.lastStopDate = today
	}
	s.consecutiveStops++
}

func (s *AVWAPState) RecordWin() {
	s.stopMu.Lock()
	defer s.stopMu.Unlock()
	s.consecutiveStops = 0
}

func (s *AVWAPState) ConsecutiveStops() int {
	s.stopMu.Lock()
	defer s.stopMu.Unlock()
	today := time.Now().UTC().Format("2006-01-02")
	if today != s.lastStopDate {
		return 0
	}
	return s.consecutiveStops
}

func (s *AVWAPState) OnH4Candle(bar OHLCV, now time.Time, openPositions int, maxConcurrent int) *Signal {
	if len(s.cfg.TradingSessions) > 0 && !s.inAnySession(now) {
		return &Signal{Action: "none", Reason: "outside trading session"}
	}

	if s.cfg.MaxConsecutiveStops > 0 && s.ConsecutiveStops() >= s.cfg.MaxConsecutiveStops {
		return &Signal{Action: "none", Reason: "daily stop limit reached"}
	}

	if maxConcurrent > 0 && openPositions >= maxConcurrent {
		return &Signal{Action: "none", Reason: "max concurrent positions"}
	}

	anchors := s.Anchors()
	if len(anchors) == 0 {
		return &Signal{Action: "none", Reason: "no anchors loaded"}
	}

	closePrice := bar.Close
	rsi := s.GetH1RSI()
	volMA := s.volumeMA()

	var bestSig *Signal

	proximity := s.cfg.ProximityToAvwapPct
	if proximity <= 0 {
		proximity = 0.005
	}
	wickMin := s.cfg.WickRejectionMinPct
	if wickMin <= 0 {
		wickMin = 0.005
	}
	volMult := s.cfg.VolumeMultiplier
	if volMult <= 0 {
		volMult = 1.2
	}

	for _, anchor := range anchors {
		avwap := anchor.AVWAP()
		if avwap == 0 {
			continue
		}
		dist := DistanceToAVWAPPct(closePrice, avwap)
		if dist > proximity {
			continue
		}

		if anchor.Type == AnchorLow {
			if closePrice <= avwap {
				continue
			}
			lowerWick := closePrice - bar.Low
			if lowerWick < avwap*wickMin {
				continue
			}
			if rsi == 0 || rsi > s.cfg.RSILongMax {
				continue
			}
			if volMA > 0 && bar.Volume < volMA*volMult {
				continue
			}
			tp1, _ := NextAVWAPAbove(closePrice, anchors)
			tp2, _ := NextAVWAPBelow(avwap, anchors)
			if tp1 == 0 {
				slDist := closePrice - avwap*(1-s.cfg.StopDistancePct)
				tp1 = closePrice + 1.5*slDist
			}
			if tp2 == 0 || tp2 <= tp1 {
				slDist := closePrice - avwap*(1-s.cfg.StopDistancePct)
				tp2 = closePrice + 2.5*slDist
			}
			sl := avwap * (1 - s.cfg.StopDistancePct)
			conf := ConfluenceCount(closePrice, anchors, proximity)

			candidate := &Signal{
				Action:          "buy",
				Side:            "BUY",
				PositionSide:    "LONG",
				EntryPrice:      closePrice,
				SLPrice:         sl,
				TP1Price:        tp1,
				TP2Price:        tp2,
				Anchor:          anchor,
				AVWAPAtEntry:    avwap,
				ConfluenceCount: conf,
				H1RSI:           rsi,
			}
			if bestSig == nil || conf > bestSig.ConfluenceCount {
				bestSig = candidate
			}
			continue
		}

		if anchor.Type == AnchorHigh {
			if closePrice >= avwap {
				continue
			}
			upperWick := bar.High - closePrice
			if upperWick < avwap*wickMin {
				continue
			}
			if rsi == 0 || rsi < s.cfg.RSIShortMin {
				continue
			}
			if volMA > 0 && bar.Volume < volMA*volMult {
				continue
			}
			tp1, _ := NextAVWAPBelow(closePrice, anchors)
			tp2, _ := NextAVWAPAbove(avwap, anchors)
			if tp1 == 0 {
				slDist := avwap*(1+s.cfg.StopDistancePct) - closePrice
				tp1 = closePrice - 1.5*slDist
			}
			if tp2 == 0 || tp2 >= tp1 {
				slDist := avwap*(1+s.cfg.StopDistancePct) - closePrice
				tp2 = closePrice - 2.5*slDist
			}
			sl := avwap * (1 + s.cfg.StopDistancePct)
			conf := ConfluenceCount(closePrice, anchors, proximity)

			candidate := &Signal{
				Action:          "sell",
				Side:            "SELL",
				PositionSide:    "SHORT",
				EntryPrice:      closePrice,
				SLPrice:         sl,
				TP1Price:        tp1,
				TP2Price:        tp2,
				Anchor:          anchor,
				AVWAPAtEntry:    avwap,
				ConfluenceCount: conf,
				H1RSI:           rsi,
			}
			if bestSig == nil || conf > bestSig.ConfluenceCount {
				bestSig = candidate
			}
		}
	}

	if bestSig == nil {
		return &Signal{Action: "none", Reason: "no aVWAP setup"}
	}

	logger.Info("aVWAP: signal generated", map[string]interface{}{
		"side":         bestSig.PositionSide,
		"entry":        bestSig.EntryPrice,
		"sl":           bestSig.SLPrice,
		"tp1":          bestSig.TP1Price,
		"tp2":          bestSig.TP2Price,
		"avwap":        bestSig.AVWAPAtEntry,
		"anchor_id":    bestSig.Anchor.ID,
		"anchor_type":  bestSig.Anchor.Type,
		"anchor_price": bestSig.Anchor.AnchorPrice,
		"confluence":   bestSig.ConfluenceCount,
		"h1_rsi":       bestSig.H1RSI,
	})
	return bestSig
}

func (s *AVWAPState) inAnySession(now time.Time) bool {
	mins := now.Hour()*60 + now.Minute()
	for _, sess := range s.cfg.TradingSessions {
		sh, sm := config.ParseHHMM(sess.StartUTC)
		eh, em := config.ParseHHMM(sess.EndUTC)
		start := sh*60 + sm
		end := eh*60 + em
		if start == 0 && end == 0 {
			continue
		}
		if end < start {
			if mins >= start || mins < end {
				return true
			}
		} else {
			if mins >= start && mins < end {
				return true
			}
		}
	}
	return false
}
