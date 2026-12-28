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

type ScalperStrategy struct {
	cfg     config.ScalperConfig
	risk    config.RiskConfig
	saxoCfg config.SaxoConfig
	client  *saxo.Client
	db      *db.DB
	log     *logger.Logger

	closes  []float64
	highs   []float64
	lows    []float64
	maxBuf  int

	sessionTrades int
	currentDate   string
}

func NewScalperStrategy(cfg config.ScalperConfig, risk config.RiskConfig, saxoCfg config.SaxoConfig,
	client *saxo.Client, database *db.DB, log *logger.Logger) *ScalperStrategy {
	maxBuf := cfg.EMASlow + 50
	if cfg.RSIPeriod+50 > maxBuf {
		maxBuf = cfg.RSIPeriod + 50
	}
	return &ScalperStrategy{
		cfg: cfg, risk: risk, saxoCfg: saxoCfg,
		client: client, db: database, log: log,
		maxBuf: maxBuf,
	}
}

func (s *ScalperStrategy) Name() string { return "scalper" }

func (s *ScalperStrategy) WarmUp(ctx context.Context) {
	var saxoCandles []saxo.HistoricalCandle; var err error = fmt.Errorf("disabled")
	if err == nil && len(saxoCandles) > 0 {
		for _, c := range saxoCandles {
			s.AddCandle(c.Open, c.High, c.Low, c.Close)
		}
		for _, c := range saxoCandles {
			_ = s.db.UpsertCandle(ctx, "M5", c.Time, c.Open, c.High, c.Low, c.Close, 1)
		}
		s.log.Info("⚡ scalper warmed up with %d candles from Saxo API", len(saxoCandles))
		return
	}
	if err != nil {
		s.log.Warn("scalper: Saxo candles failed (%v), falling back to DB", err)
	}

	dbCandles, err := s.db.GetRecentCandles(ctx, "M5", s.maxBuf)
	if err != nil {
		s.log.Error("scalper warmup: %v", err)
		return
	}
	for _, c := range dbCandles {
		s.AddCandle(c.O, c.H, c.L, c.C)
	}
	s.log.Info("⚡ scalper warmed up with %d candles from DB (need %d for EMA%d)",
		len(dbCandles), s.cfg.EMASlow, s.cfg.EMASlow)
}

func (s *ScalperStrategy) AddCandle(o, h, l, c float64) {
	s.closes = append(s.closes, c)
	s.highs = append(s.highs, h)
	s.lows = append(s.lows, l)

	if len(s.closes) > s.maxBuf {
		s.closes = s.closes[len(s.closes)-s.maxBuf:]
		s.highs = s.highs[len(s.highs)-s.maxBuf:]
		s.lows = s.lows[len(s.lows)-s.maxBuf:]
	}
}

func (s *ScalperStrategy) Tick(ctx context.Context, bid, ask, mid float64, now time.Time) error {
	utcNow := now.UTC()
	today := utcNow.Format("2006-01-02")
	timeStr := fmt.Sprintf("%02d:%02d", utcNow.Hour(), utcNow.Minute())

	if today != s.currentDate {
		s.currentDate = today
		s.sessionTrades = 0
	}

	if !s.isActiveSession(timeStr) {
		return nil
	}

	spread := (ask - bid) * 100
	if spread > float64(s.cfg.SpreadMaxPips) {
		s.log.Debug("scalper: spread %.0f > max %d — skipping", spread, s.cfg.SpreadMaxPips)
		return nil
	}

	if s.sessionTrades >= s.cfg.MaxTradesPerSession {
		return nil
	}

	hasOpen, openID, err := s.db.HasOpenXAUTrade(ctx)
	if err != nil {
		return err
	}
	if hasOpen {
		s.log.Info("⏸️ SCALP signal blocked: existing trade #%d still open", openID)
		return nil
	}

	if len(s.closes) < s.cfg.EMASlow+5 {
		return nil
	}

	emaFast := EMA(s.closes, s.cfg.EMAFast)
	emaSlow := EMA(s.closes, s.cfg.EMASlow)
	rsi := RSI(s.closes, s.cfg.RSIPeriod)
	atr := ATR(s.highs, s.lows, s.closes, s.cfg.ATRPeriod)

	last := len(s.closes) - 1
	if emaFast == nil || emaSlow == nil || rsi == nil || atr == nil {
		return nil
	}

	fastVal := emaFast[last]
	slowVal := emaSlow[last]
	rsiVal := rsi[last]
	atrVal := LastNonZero(atr)
	price := s.closes[last]

	if fastVal == 0 || slowVal == 0 || atrVal == 0 {
		return nil
	}

	trendDir := "UP"
	if fastVal < slowVal {
		trendDir = "DOWN"
	}
	distPct := ((price - fastVal) / fastVal) * 100
	s.log.Info("⚡ SCALP EVAL: price=$%.2f, EMA20=$%.2f, EMA50=$%.2f, RSI=%.1f, ATR=$%.2f, trend=%s, dist=%.3f%%",
		price, fastVal, slowVal, rsiVal, atrVal, trendDir, distPct)

	signal := s.evaluateSignal(price, fastVal, slowVal, rsiVal)
	if signal == "" {
		return nil
	}

	balance, err := s.client.GetBalance(ctx)
	if err != nil {
		return err
	}
	riskAmount := balance * (s.cfg.RiskPct / 100.0)
	slDistance := atrVal * s.cfg.SLATRMultiplier
	if slDistance <= 0 {
		return nil
	}
	positionOz := math.Floor(riskAmount / slDistance)
	if positionOz > s.risk.MaxPositionOz {
		positionOz = s.risk.MaxPositionOz
	}
	if positionOz < 1 {
		positionOz = 1
	}

	var slPrice, tpPrice float64
	if signal == "Buy" {
		slPrice = saxo.RoundToTick(mid - slDistance)
		tpPrice = saxo.RoundToTick(mid + slDistance*s.cfg.TPRRRatio)
	} else {
		slPrice = saxo.RoundToTick(mid + slDistance)
		tpPrice = saxo.RoundToTick(mid - slDistance*s.cfg.TPRRRatio)
	}

	order := saxo.OrderRequest{
		AccountKey: s.saxoCfg.AccountKey,
		UIC:        s.saxoCfg.UIC,
		AssetType:  s.saxoCfg.AssetType,
		BuySell:    signal,
		Amount:     positionOz,
		OrderType:  "Market",
		OrderDuration: saxo.OrderDuration{DurationType: "DayOrder"},
		ExternalRef: fmt.Sprintf("scalp-%s-%s-%d", signal, today, s.sessionTrades),
	}

	orderID, err := s.client.PlaceOrder(ctx, order)
	if err != nil {
		s.log.Error("scalper: place order: %v", err)
		return err
	}

	extRef := order.ExternalRef
	positionID := ""
	for retry := 0; retry < 5; retry++ {
		time.Sleep(2 * time.Second)
		positions, posErr := s.client.GetParsedPositions(ctx)
		if posErr == nil {
			for _, p := range positions {
				if p.UIC == s.saxoCfg.UIC && p.ExternalRef == extRef {
					positionID = p.PositionID
					break
				}
			}
			if positionID == "" {
				for _, p := range positions {
					if p.UIC == s.saxoCfg.UIC && p.SourceOrderID == orderID {
						positionID = p.PositionID
						break
					}
				}
			}
			if positionID == "" {
				for _, p := range positions {
					if p.UIC == s.saxoCfg.UIC && p.BuySell == signal {
						positionID = p.PositionID
						break
					}
				}
			}
		}
		if positionID != "" {
			break
		}
		s.log.Debug("scalper: waiting for position fill (attempt %d/5, ref=%s)", retry+1, extRef)
	}

	var capturedSLOrderID string
	if positionID != "" {
		slOrderID, slErr := s.client.PlaceSLTP(ctx, signal, positionOz, "Stop", slPrice, positionID)
		if slErr != nil {
			s.log.Error("scalper: place SL: %v — trying fallback", slErr)
			slOrderID2, slErr2 := s.client.PlaceStopOrder(ctx, signal, positionOz, slPrice)
			if slErr2 != nil {
				s.log.Error("🚨 CRITICAL: SL NOT PLACED for trade! Closing position immediately: %v", slErr2)
				_ = s.client.ClosePosition(ctx, positionID, signal, positionOz)
				return fmt.Errorf("SL placement failed, position closed for safety")
			}
			capturedSLOrderID = slOrderID2
			s.log.Info("⚡ SL placed (fallback): order=%s @ $%.2f", slOrderID2, slPrice)
		} else {
			capturedSLOrderID = slOrderID
			s.log.Info("⚡ SL placed: order=%s @ $%.2f", slOrderID, slPrice)
		}
	} else {
		slOrderID, slErr := s.client.PlaceStopOrder(ctx, signal, positionOz, slPrice)
		if slErr != nil {
			s.log.Error("🚨 CRITICAL: SL NOT PLACED, no PositionId, closing via market: %v", slErr)
			closeSide := "Sell"
			if signal == "Sell" {
				closeSide = "Buy"
			}
			closeOrder := saxo.OrderRequest{
				AccountKey: s.saxoCfg.AccountKey,
				UIC:        s.saxoCfg.UIC,
				AssetType:  s.saxoCfg.AssetType,
				BuySell:    closeSide,
				Amount:     positionOz,
				OrderType:  "Market",
				OrderDuration: saxo.OrderDuration{DurationType: "DayOrder"},
				ExternalRef: fmt.Sprintf("emergency-close-%s-%d", signal, s.sessionTrades),
			}
			_, _ = s.client.PlaceOrder(ctx, closeOrder)
			return fmt.Errorf("SL placement failed, emergency close")
		}
		capturedSLOrderID = slOrderID
		s.log.Info("⚡ SL placed (no posID): order=%s @ $%.2f", slOrderID, slPrice)
	}

	tradeID, err := s.db.OpenTrade(ctx, "scalper", signal, mid, positionOz, slPrice, orderID)
	if err != nil {
		s.log.Error("scalper: record trade: %v", err)
	}
	if tradeID > 0 {
		if positionID != "" {
			_ = s.db.UpdateTradePositionID(ctx, tradeID, positionID)
		}
		if capturedSLOrderID != "" {
			_ = s.db.SetTradeSLOrderID(ctx, tradeID, capturedSLOrderID)
		}
		meta := &db.TradeMetadata{EntryATR: atrVal, TPStage: 0}
		_ = s.db.SetTradeMetadata(ctx, tradeID, meta)
	}

	s.sessionTrades++
	s.log.Info("⚡ SCALP %s: %.0f oz @ $%.2f, SL=$%.2f, TP=$%.2f, ATR=$%.2f, RSI=%.1f, pos=%s",
		signal, positionOz, mid, slPrice, tpPrice, atrVal, rsiVal, positionID)

	return nil
}

func (s *ScalperStrategy) evaluateSignal(price, emaFast, emaSlow, rsi float64) string {
	if emaFast > emaSlow {
		distPct := ((price - emaFast) / emaFast) * 100
		if distPct < 0.15 && distPct > -0.5 && rsi < 50 && rsi > s.cfg.RSIOversold {
			return "Buy"
		}
	}

	if emaFast < emaSlow {
		distPct := ((emaFast - price) / emaFast) * 100
		if distPct < 0.15 && distPct > -0.5 && rsi > 50 && rsi < s.cfg.RSIOverbought {
			return "Sell"
		}
	}

	return ""
}

func (s *ScalperStrategy) isActiveSession(timeStr string) bool {
	sess := s.cfg.Sessions
	return (timeStr >= sess.LondonStartUTC && timeStr < sess.LondonEndUTC) ||
		(timeStr >= sess.NYStartUTC && timeStr < sess.NYEndUTC)
}
