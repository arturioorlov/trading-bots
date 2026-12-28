package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"petya-xau/internal/bingx"
	"petya-xau/internal/config"
	"petya-xau/internal/db"
	"petya-xau/internal/logger"
	"petya-xau/internal/strategy"
)

type killSwitchTracker struct {
	mu    sync.Mutex
	state map[int64]int
}

func newKillSwitchTracker() *killSwitchTracker {
	return &killSwitchTracker{state: map[int64]int{}}
}

func (k *killSwitchTracker) Increment(id int64) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.state[id]++
	return k.state[id]
}

func (k *killSwitchTracker) Reset(id int64) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.state, id)
}

func (k *killSwitchTracker) Get(id int64) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.state[id]
}

func main() {
	cfgPath := flag.String("config", "configs/petya-xau.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FATAL: load config: %s\n", err)
		os.Exit(1)
	}

	logger.Info("petya-xau starting", map[string]interface{}{
		"symbol": cfg.General.Symbol,
		"env":    cfg.General.Env,
	})

	database, err := db.New(cfg.Database.DSN())
	if err != nil {
		logger.Error("db connect failed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}
	defer database.Close()
	logger.Info("db connected")

	apiKey := os.Getenv("BINGX_API_KEY")
	secretKey := os.Getenv("BINGX_SECRET_KEY")
	if apiKey == "" || secretKey == "" {
		logger.Error("missing BingX environment credentials")
		os.Exit(1)
	}

	client := bingx.NewClient(apiKey, secretKey, cfg.BingX.GetBaseURLs(cfg.General.Env), cfg.BingX.TimeoutSec, cfg.BingX.RecvWindow)

	bal, err := client.GetBalance()
	if err != nil {
		logger.Error("BingX connect failed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}
	logger.Info("BingX connected", map[string]interface{}{
		"env": cfg.General.Env, "balance": bal.Balance, "equity": bal.Equity,
	})

	leverage := cfg.General.Leverage
	if leverage == 0 {
		leverage = 15
	}
	if err := client.SetLeverage(cfg.General.Symbol, "LONG", leverage); err != nil {
		logger.Warn("set leverage LONG failed", map[string]interface{}{"error": err.Error()})
	}
	if err := client.SetLeverage(cfg.General.Symbol, "SHORT", leverage); err != nil {
		logger.Warn("set leverage SHORT failed", map[string]interface{}{"error": err.Error()})
	}
	logger.Info("leverage set for LONG and SHORT", map[string]interface{}{"leverage": leverage})

	if err := client.SetMarginType(cfg.General.Symbol, "ISOLATED"); err != nil {
		logger.Warn("set margin type failed (may already be ISOLATED)", map[string]interface{}{"error": err.Error()})
	}

	avwapStrat := strategy.NewAVWAP(cfg.Strategy)
	posManager := strategy.NewPositionManager(cfg.PositionManager)
	pauseChecker := strategy.NewPauseChecker(cfg.Pause)
	killTracker := newKillSwitchTracker()

	ctx := context.Background()

	d1Limit := cfg.Anchors.HistoryDays
	if d1Limit == 0 {
		d1Limit = 90
	}
	d1Klines, err := client.GetKlines(cfg.General.Symbol, "1d", d1Limit)
	if err != nil {
		logger.Error("warmup: D1 klines failed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}
	d1Bars := klinesToOHLCV(d1Klines)
	logger.Info("warmup: D1 loaded", map[string]interface{}{"bars": len(d1Bars)})

	h4Klines, err := client.GetKlines(cfg.General.Symbol, "4h", 200)
	if err != nil {
		logger.Error("warmup: H4 klines failed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}
	h4Bars := klinesToOHLCV(h4Klines)
	logger.Info("warmup: H4 loaded", map[string]interface{}{"bars": len(h4Bars)})

	h1Klines, err := client.GetKlines(cfg.General.Symbol, "1h", 100)
	if err != nil {
		logger.Warn("warmup: H1 klines failed (RSI starts at 0)", map[string]interface{}{"error": err.Error()})
	}
	h1Bars := klinesToOHLCV(h1Klines)
	if len(h1Bars) >= cfg.Strategy.RSIPeriod+1 {
		closes := make([]float64, len(h1Bars))
		for i, b := range h1Bars {
			closes[i] = b.Close
		}
		rsi := strategy.RSI(closes, cfg.Strategy.RSIPeriod)
		avwapStrat.UpdateH1RSI(rsi)
		logger.Info("warmup: H1 RSI initialized", map[string]interface{}{"rsi": rsi})
	}

	anchorsJSON, _ := database.GetState(ctx, "anchors_json")
	var anchors []*strategy.Anchor
	if anchorsJSON != "" {
		anchors, err = strategy.DeserializeAnchors(anchorsJSON)
		if err != nil {
			logger.Warn("anchors: deserialize failed, will detect fresh", map[string]interface{}{"error": err.Error()})
			anchors = nil
		} else {
			logger.Info("anchors: loaded from bot_state", map[string]interface{}{"count": len(anchors)})
		}
	}
	if len(anchors) == 0 {
		anchors = detectAndBuildAnchors(d1Bars, h4Bars, &cfg.Anchors)
		logger.Info("anchors: detected fresh", map[string]interface{}{"count": len(anchors)})
		if s, err := strategy.SerializeAnchors(anchors); err == nil {
			_ = database.SetState(ctx, "anchors_json", s)
			_ = database.SetState(ctx, "anchors_refreshed_at", time.Now().UTC().Format(time.RFC3339))
		}
	}
	avwapStrat.SetAnchors(anchors)

	for _, b := range h4Bars {
		avwapStrat.AppendH4Volume(b.Volume)
	}

	_ = database.SetState(ctx, "status", "running")
	_ = database.SetState(ctx, "started_at", time.Now().UTC().Format(time.RFC3339))

	go h1RSIUpdater(ctx, client, avwapStrat, cfg)
	go h4SignalEvaluator(ctx, client, database, avwapStrat, posManager, pauseChecker, killTracker, cfg, leverage)
	go d1AnchorRefresher(ctx, client, database, avwapStrat, cfg)

	pollSec := cfg.General.PollIntervalSec
	if pollSec == 0 {
		pollSec = 10
	}
	ticker := time.NewTicker(time.Duration(pollSec) * time.Second)
	logSec := cfg.General.LogIntervalSec
	if logSec == 0 {
		logSec = 600
	}
	logTicker := time.NewTicker(time.Duration(logSec) * time.Second)
	defer ticker.Stop()
	defer logTicker.Stop()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	logger.Info("main loop started", map[string]interface{}{
		"poll_sec": pollSec, "symbol": cfg.General.Symbol,
	})

	for {
		select {
		case <-sigCh:
			logger.Info("shutdown signal received")
			_ = database.SetState(ctx, "status", "stopped")
			return

		case <-logTicker.C:
			logStatus(ctx, client, database, cfg)

		case <-ticker.C:
			now := time.Now().UTC()

			bid, ask, mid, err := client.GetPrice(cfg.General.Symbol)
			if err != nil {
				logger.Error("get price failed", map[string]interface{}{"error": err.Error()})
				continue
			}
			tick := db.Tick{TS: now, Bid: bid, Ask: ask, Mid: mid}
			if err := database.InsertTick(ctx, tick); err != nil {
				logger.Error("save tick failed", map[string]interface{}{"error": err.Error()})
			}

			openTrades, _ := database.GetOpenTrades(ctx)
			positions, posErr := client.GetPositions(cfg.General.Symbol)
			if posErr == nil {
				exchangeQty := map[string]float64{"LONG": 0, "SHORT": 0}
				exchangeAvg := map[string]float64{"LONG": 0, "SHORT": 0}
				for _, p := range positions {
					amt := p.PositionAmt
					if amt < 0 {
						amt = -amt
					}
					if amt < 0.00001 {
						continue
					}
					exchangeQty[p.PositionSide] += amt
					exchangeAvg[p.PositionSide] = p.AvgPrice
				}

				dbBySide := map[string][]db.Trade{"LONG": {}, "SHORT": {}}
				for _, t := range openTrades {
					if t.PositionSide == "LONG" || t.PositionSide == "SHORT" {
						dbBySide[t.PositionSide] = append(dbBySide[t.PositionSide], t)
					}
				}

				for _, side := range []string{"LONG", "SHORT"} {
					dbQty := 0.0
					for _, t := range dbBySide[side] {
						dbQty += t.Quantity
					}
					exQty := exchangeQty[side]
					diff := dbQty - exQty
					tol := 0.00001

					if diff > tol {
						trades := dbBySide[side]
						for i := 0; i < len(trades); i++ {
							for j := i + 1; j < len(trades); j++ {
								if trades[j].OpenedAt.Before(trades[i].OpenedAt) {
									trades[i], trades[j] = trades[j], trades[i]
								}
							}
						}
						remaining := diff
						for _, t := range trades {
							if remaining <= tol {
								break
							}
							if time.Since(t.OpenedAt) < 60*time.Second {
								continue
							}
							exitEst := mid
							if t.SLPrice > 0 {
								exitEst = t.SLPrice
							}
							ghostPnL := 0.0
							if t.PositionSide == "LONG" {
								ghostPnL = (exitEst - t.EntryPrice) * t.Quantity
							} else {
								ghostPnL = (t.EntryPrice - exitEst) * t.Quantity
							}
							logger.Warn("reconciler: ghost DB trade closed", map[string]interface{}{
								"trade_id": t.ID, "side": t.PositionSide,
								"db_qty": t.Quantity, "est_pnl": ghostPnL, "exit_est": exitEst,
							})
							_ = database.CloseTrade(ctx, t.ID, exitEst, ghostPnL)
							killTracker.Reset(t.ID)
							remaining -= t.Quantity
						}
					} else if diff < -tol {
						logger.Warn("reconciler: untracked exchange position", map[string]interface{}{
							"side": side, "ex_qty": exQty, "db_qty": dbQty, "diff": diff,
						})
						newTrade := &db.Trade{
							Strategy:     "external_reconciled",
							Symbol:       cfg.General.Symbol,
							Side:         func() string { if side == "LONG" { return "BUY" }; return "SELL" }(),
							PositionSide: side,
							EntryPrice:   exchangeAvg[side],
							Quantity:     -diff,
							OrigQuantity: -diff,
							Status:       "open",
							Metadata: map[string]interface{}{
								"reconciled": true,
								"source":     "external_position_detected",
							},
							OpenedAt: time.Now().UTC(),
						}
						if err := database.InsertTrade(ctx, newTrade); err != nil {
							logger.Error("reconciler: insert reconciled failed", map[string]interface{}{"error": err.Error()})
						}
					}
				}
				openTrades, _ = database.GetOpenTrades(ctx)
			}

			for _, t := range openTrades {
				if t.Strategy != "avwap" {
					continue
				}
				avwapAtEntry := 0.0
				if v, ok := t.Metadata["avwap_at_entry"]; ok {
					if f, ok := v.(float64); ok {
						avwapAtEntry = f
					}
				}
				mt := strategy.ManagedTrade{
					ID:                t.ID,
					Side:              t.PositionSide,
					EntryPrice:        t.EntryPrice,
					Quantity:          t.Quantity,
					OrigQuantity:      t.OrigQuantity,
					SLPrice:           t.SLPrice,
					TP1Price:          t.TP1Price,
					TP2Price:          t.TP2Price,
					TPStage:           t.TPStage,
					AnchorAVWAP:       avwapAtEntry,
					H4ClosesPastAVWAP: killTracker.Get(t.ID),
				}
				action := posManager.Check(mt, mid)
				handlePositionAction(ctx, action, &t, client, database, cfg, avwapStrat, killTracker)
			}

			_ = bid
			_ = ask
		}
	}
}

func klinesToOHLCV(klines []bingx.Kline) []strategy.OHLCV {
	out := make([]strategy.OHLCV, len(klines))
	for i, k := range klines {
		out[i] = strategy.OHLCV{
			Time:   time.UnixMilli(k.OpenTime).UTC(),
			Open:   k.Open,
			High:   k.High,
			Low:    k.Low,
			Close:  k.Close,
			Volume: k.Volume,
		}
	}
	for i := 1; i < len(out); i++ {
		if out[i].Time.Before(out[i-1].Time) {
			for a := 0; a < len(out); a++ {
				for b := a + 1; b < len(out); b++ {
					if out[b].Time.Before(out[a].Time) {
						out[a], out[b] = out[b], out[a]
					}
				}
			}
			break
		}
	}
	return out
}

func detectAndBuildAnchors(d1Bars, h4Bars []strategy.OHLCV, cfg *config.Anchors) []*strategy.Anchor {
	if len(d1Bars) == 0 {
		return nil
	}
	lookback := cfg.SwingLookbackBars
	if lookback == 0 {
		lookback = 5
	}
	minRev := cfg.MinReversalPct
	if minRev == 0 {
		minRev = 0.025
	}
	maxActive := cfg.MaxActive
	if maxActive == 0 {
		maxActive = 8
	}
	highIdxs, lowIdxs := strategy.DetectSwings(d1Bars, lookback)
	highIdxs = strategy.FilterSignificant(highIdxs, d1Bars, true, minRev)
	lowIdxs = strategy.FilterSignificant(lowIdxs, d1Bars, false, minRev)
	logger.Info("anchors: detected swings", map[string]interface{}{
		"d1_bars": len(d1Bars), "highs": len(highIdxs), "lows": len(lowIdxs),
	})
	anchors := strategy.BuildAnchorsFromSwings(d1Bars, highIdxs, lowIdxs, maxActive)

	for _, a := range anchors {
		a.CumPV = 0
		a.CumV = 0
		a.LastIdx = -1
		fromIdx := 0
		for i, bar := range h4Bars {
			if !bar.Time.Before(a.AnchorTime) {
				fromIdx = i
				break
			}
		}
		for i := fromIdx; i < len(h4Bars); i++ {
			a.UpdateWithBar(h4Bars[i], i)
		}
	}
	return anchors
}

func h1RSIUpdater(ctx context.Context, client *bingx.Client, strat *strategy.AVWAPState, cfg *config.Config) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			period := cfg.Strategy.RSIPeriod
			if period == 0 {
				period = 14
			}
			klines, err := client.GetKlines(cfg.General.Symbol, "1h", period+5)
			if err != nil {
				logger.Warn("h1_rsi: GetKlines failed", map[string]interface{}{"error": err.Error()})
				continue
			}
			closes := make([]float64, len(klines))
			for i, k := range klines {
				closes[i] = k.Close
			}
			rsi := strategy.RSI(closes, period)
			strat.UpdateH1RSI(rsi)
			logger.Info("h1_rsi: updated", map[string]interface{}{"rsi": rsi})
		}
	}
}

func h4SignalEvaluator(ctx context.Context, client *bingx.Client, database *db.DB,
	strat *strategy.AVWAPState, posManager *strategy.PositionManager,
	pauseChecker *strategy.PauseChecker, killTracker *killSwitchTracker,
	cfg *config.Config, leverage int) {

	for {
		now := time.Now().UTC()
		nextH4 := nextH4Close(now)
		wait := nextH4.Sub(now) + 30*time.Second
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}

		evaluateH4(ctx, client, database, strat, posManager, pauseChecker, killTracker, cfg, leverage)
	}
}

func nextH4Close(now time.Time) time.Time {
	h := now.Hour()
	nextH := ((h / 4) + 1) * 4
	d := now
	if nextH >= 24 {
		d = d.Add(24 * time.Hour)
		nextH -= 24
	}
	return time.Date(d.Year(), d.Month(), d.Day(), nextH, 0, 0, 0, time.UTC)
}

func evaluateH4(ctx context.Context, client *bingx.Client, database *db.DB,
	strat *strategy.AVWAPState, posManager *strategy.PositionManager,
	pauseChecker *strategy.PauseChecker, killTracker *killSwitchTracker,
	cfg *config.Config, leverage int) {

	now := time.Now().UTC()
	klines, err := client.GetKlines(cfg.General.Symbol, "4h", 5)
	if err != nil {
		logger.Warn("h4_eval: GetKlines failed", map[string]interface{}{"error": err.Error()})
		return
	}
	bars := klinesToOHLCV(klines)
	if len(bars) < 2 {
		return
	}
	lastClosed := bars[len(bars)-2]
	logger.Info("h4_eval: tick", map[string]interface{}{
		"bar_time":   lastClosed.Time.Format(time.RFC3339),
		"bar_close":  lastClosed.Close,
		"bar_volume": lastClosed.Volume,
	})

	idx := int(lastClosed.Time.Unix() / (4 * 3600))
	strat.UpdateAnchorsWithBar(lastClosed, idx)
	strat.AppendH4Volume(lastClosed.Volume)

	if s, err := strategy.SerializeAnchors(strat.Anchors()); err == nil {
		_ = database.SetState(ctx, "anchors_json", s)
	}

	openTrades, _ := database.GetOpenTrades(ctx)
	for _, t := range openTrades {
		if t.Strategy != "avwap" {
			continue
		}
		avwapAtEntry := 0.0
		if v, ok := t.Metadata["avwap_at_entry"]; ok {
			if f, ok := v.(float64); ok {
				avwapAtEntry = f
			}
		}
		if avwapAtEntry == 0 {
			continue
		}
		past := false
		if t.PositionSide == "LONG" && lastClosed.Close < avwapAtEntry {
			past = true
		}
		if t.PositionSide == "SHORT" && lastClosed.Close > avwapAtEntry {
			past = true
		}
		if past {
			n := killTracker.Increment(t.ID)
			logger.Info("h4_eval: H4 close past anchor aVWAP", map[string]interface{}{
				"trade_id": t.ID, "side": t.PositionSide,
				"close": lastClosed.Close, "avwap": avwapAtEntry, "consecutive": n,
			})
		} else {
			killTracker.Reset(t.ID)
		}
	}

	if paused, reason := pauseChecker.IsPaused(now, 0); paused {
		logger.Info("h4_eval: paused — skipping signal evaluation", map[string]interface{}{"reason": reason})
		return
	}

	if cfg.Strategy.RangeBreakHigh > 0 && lastClosed.Close > cfg.Strategy.RangeBreakHigh {
		logger.Info("h4_eval: range broken UP — pausing entries", map[string]interface{}{
			"close": lastClosed.Close, "threshold": cfg.Strategy.RangeBreakHigh,
		})
		return
	}
	if cfg.Strategy.RangeBreakLow > 0 && lastClosed.Close < cfg.Strategy.RangeBreakLow {
		logger.Info("h4_eval: range broken DOWN — pausing entries", map[string]interface{}{
			"close": lastClosed.Close, "threshold": cfg.Strategy.RangeBreakLow,
		})
		return
	}

	maxConcurrent := cfg.Risk.MaxConcurrentPos
	if maxConcurrent == 0 {
		maxConcurrent = 2
	}
	openCount := 0
	for _, t := range openTrades {
		if t.Strategy == "avwap" {
			openCount++
		}
	}
	sig := strat.OnH4Candle(lastClosed, now, openCount, maxConcurrent)
	if sig.Action == "none" {
		logger.Info("h4_eval: no signal", map[string]interface{}{"reason": sig.Reason})
		return
	}
	handleAVWAPSignal(ctx, sig, client, database, cfg, leverage, killTracker)
}

func d1AnchorRefresher(ctx context.Context, client *bingx.Client, database *db.DB,
	strat *strategy.AVWAPState, cfg *config.Config) {
	for {
		now := time.Now().UTC()
		next := nextDailyTick(now)
		wait := next.Sub(now)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}

		refreshHours := cfg.Anchors.RefreshIntervalHours
		if refreshHours == 0 {
			refreshHours = 168
		}
		lastRefresh, _ := database.GetState(ctx, "anchors_refreshed_at")
		shouldRefresh := false
		if lastRefresh == "" {
			shouldRefresh = true
		} else {
			t, err := time.Parse(time.RFC3339, lastRefresh)
			if err != nil || time.Since(t) > time.Duration(refreshHours)*time.Hour {
				shouldRefresh = true
			}
		}
		if !shouldRefresh {
			continue
		}
		logger.Info("d1_refresh: refreshing anchors")
		d1Limit := cfg.Anchors.HistoryDays
		if d1Limit == 0 {
			d1Limit = 90
		}
		d1Klines, err := client.GetKlines(cfg.General.Symbol, "1d", d1Limit)
		if err != nil {
			logger.Warn("d1_refresh: GetKlines failed", map[string]interface{}{"error": err.Error()})
			continue
		}
		h4Klines, err := client.GetKlines(cfg.General.Symbol, "4h", 200)
		if err != nil {
			logger.Warn("d1_refresh: H4 klines failed", map[string]interface{}{"error": err.Error()})
			continue
		}
		anchors := detectAndBuildAnchors(klinesToOHLCV(d1Klines), klinesToOHLCV(h4Klines), &cfg.Anchors)
		strat.SetAnchors(anchors)
		if s, err := strategy.SerializeAnchors(anchors); err == nil {
			_ = database.SetState(ctx, "anchors_json", s)
			_ = database.SetState(ctx, "anchors_refreshed_at", time.Now().UTC().Format(time.RFC3339))
		}
		logger.Info("d1_refresh: anchors refreshed", map[string]interface{}{"count": len(anchors)})
	}
}

func nextDailyTick(now time.Time) time.Time {
	next := time.Date(now.Year(), now.Month(), now.Day(), 0, 5, 0, 0, time.UTC)
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}
	return next
}

func handleAVWAPSignal(ctx context.Context, sig *strategy.Signal, client *bingx.Client, database *db.DB, cfg *config.Config, leverage int, killTracker *killSwitchTracker) {
	if sig == nil || sig.Action == "none" {
		return
	}
	symbol := cfg.General.Symbol

	bal, err := client.GetBalance()
	if err != nil {
		logger.Error("avwap_open: get balance failed", map[string]interface{}{"error": err.Error()})
		return
	}
	effectiveBalance := bal.Balance
	if cfg.General.VirtualBalance > 0 {
		effectiveBalance = cfg.General.VirtualBalance
	}
	riskPct := cfg.Risk.RiskPerTradePct
	if riskPct == 0 {
		riskPct = 1.5
	}
	riskAmount := effectiveBalance * riskPct / 100.0

	stopDistAbs := sig.EntryPrice - sig.SLPrice
	if stopDistAbs < 0 {
		stopDistAbs = -stopDistAbs
	}
	if stopDistAbs <= 0 {
		logger.Error("avwap_open: invalid SL distance", map[string]interface{}{"sl": sig.SLPrice, "entry": sig.EntryPrice})
		return
	}
	qty := riskAmount / stopDistAbs

	now := time.Now().UTC()
	if isWeekendThinLiquidity(now) && cfg.Strategy.WeekendSizeMultiplier > 0 {
		qty *= cfg.Strategy.WeekendSizeMultiplier
		logger.Info("avwap_open: weekend size multiplier applied", map[string]interface{}{
			"multiplier": cfg.Strategy.WeekendSizeMultiplier,
		})
	}

	if cfg.Risk.MaxPositionSize > 0 && qty > cfg.Risk.MaxPositionSize {
		qty = cfg.Risk.MaxPositionSize
	}

	maxNotional := effectiveBalance * float64(leverage) * 0.95
	if cfg.General.Env == "prod-live" {
		maxNotional = 400000.0
	}
	if qty*sig.EntryPrice > maxNotional {
		qty = maxNotional / sig.EntryPrice
		logger.Info("avwap_open: qty capped by notional", map[string]interface{}{
			"capped_qty": qty, "max_notional": maxNotional,
		})
	}

	prec := cfg.General.QtyPrecision
	if prec == 0 {
		prec = 5
	}
	qty = roundFloat(qty, prec)
	if qty <= 0 {
		logger.Warn("avwap_open: qty <= 0 after sizing, skipping")
		return
	}

	result, err := client.PlaceMarketOrder(symbol, sig.Side, sig.PositionSide, qty)
	if err != nil {
		logger.Error("avwap_open: place market order failed", map[string]interface{}{"error": err.Error()})
		return
	}

	trade := &db.Trade{
		Strategy:     "avwap",
		Symbol:       cfg.General.Symbol,
		Side:         sig.Side,
		PositionSide: sig.PositionSide,
		EntryPrice:   sig.EntryPrice,
		Quantity:     qty,
		OrigQuantity: qty,
		SLPrice:      sig.SLPrice,
		TP1Price:     sig.TP1Price,
		TP2Price:     sig.TP2Price,
		TP3Price:     0,
		Status:       "open",
		OrderID:      result.OrderID,
		Metadata: map[string]interface{}{
			"strategy":          "avwap",
			"avwap_at_entry":    sig.AVWAPAtEntry,
			"anchor_id":         sig.Anchor.ID,
			"anchor_type":       string(sig.Anchor.Type),
			"anchor_price":      sig.Anchor.AnchorPrice,
			"anchor_time":       sig.Anchor.AnchorTime.Format(time.RFC3339),
			"confluence_count":  sig.ConfluenceCount,
			"h1_rsi":            sig.H1RSI,
		},
		OpenedAt: time.Now().UTC(),
	}
	if err := database.InsertTrade(ctx, trade); err != nil {
		logger.Error("avwap_open: save trade failed", map[string]interface{}{"error": err.Error()})
	}
	if trade.ID > 0 && result.OrderID != "" {
		go reconcileEntryFee(client, database, symbol, trade.ID, result.OrderID)
	}

	slSide := "SELL"
	slPosSide := "LONG"
	if sig.PositionSide == "SHORT" {
		slSide = "BUY"
		slPosSide = "SHORT"
	}
	if _, err := client.PlaceStopOrder(symbol, slSide, slPosSide, qty, sig.SLPrice); err != nil {
		logger.Error("avwap_open: CRITICAL — SL failed, emergency close!", map[string]interface{}{"error": err.Error()})
		_ = client.CloseAllPositions(symbol)
		return
	}

	logger.Info("avwap_open: trade opened", map[string]interface{}{
		"side": sig.Side, "qty": qty, "entry": sig.EntryPrice,
		"sl": sig.SLPrice, "tp1": sig.TP1Price, "tp2": sig.TP2Price,
		"avwap": sig.AVWAPAtEntry, "anchor": sig.Anchor.ID,
		"confluence": sig.ConfluenceCount, "h1_rsi": sig.H1RSI,
		"order_id": result.OrderID,
	})
}

func isWeekendThinLiquidity(now time.Time) bool {
	wd := now.Weekday()
	h := now.Hour()
	if wd == time.Saturday {
		return true
	}
	if wd == time.Sunday && h < 18 {
		return true
	}
	return false
}

func roundFloat(f float64, precision int) float64 {
	mult := math.Pow(10, float64(precision))
	return math.Floor(f*mult) / mult
}

func handlePositionAction(ctx context.Context, action *strategy.PositionAction, trade *db.Trade,
	client *bingx.Client, database *db.DB, cfg *config.Config,
	strat *strategy.AVWAPState, killTracker *killSwitchTracker) {

	if action == nil || action.Action == "none" {
		return
	}
	symbol := cfg.General.Symbol

	closeSide := "SELL"
	closePosSide := "LONG"
	if trade.PositionSide == "SHORT" {
		closeSide = "BUY"
		closePosSide = "SHORT"
	}

	switch action.Action {
	case "partial_close":
		closeOrder, err := client.PlaceMarketOrder(symbol, closeSide, closePosSide, action.CloseQty)
		if err != nil {
			if strings.Contains(err.Error(), "101205") || strings.Contains(err.Error(), "No position") {
				logger.Warn("position_manager: position gone, marking closed", map[string]interface{}{
					"trade_id": action.TradeID,
				})
				slPnL := 0.0
				if trade.SLPrice > 0 && trade.Quantity > 0 {
					if trade.PositionSide == "LONG" {
						slPnL = (trade.SLPrice - trade.EntryPrice) * trade.Quantity
					} else {
						slPnL = (trade.EntryPrice - trade.SLPrice) * trade.Quantity
					}
				}
				_ = database.CloseTrade(ctx, action.TradeID, trade.SLPrice, slPnL)
				killTracker.Reset(action.TradeID)
				if slPnL < 0 {
					strat.RecordStop()
				}
				return
			}
			logger.Error("position_manager: partial close failed", map[string]interface{}{
				"error": err.Error(), "trade_id": action.TradeID,
			})
			return
		}

		_, _, closeMid, _ := client.GetPrice(symbol)
		partialPnL := 0.0
		if trade.PositionSide == "LONG" {
			partialPnL = (closeMid - trade.EntryPrice) * action.CloseQty
		} else {
			partialPnL = (trade.EntryPrice - closeMid) * action.CloseQty
		}
		if err := database.AddPartialPnL(ctx, action.TradeID, partialPnL); err != nil {
			logger.Error("position_manager: AddPartialPnL failed", map[string]interface{}{"error": err.Error()})
		}
		go reconcileClosePnL(client, database, symbol, action.TradeID, closeOrder.OrderID, time.Now(), partialPnL)

		newQty := trade.Quantity - action.CloseQty
		if err := database.UpdateTradeTPStage(ctx, action.TradeID, action.NewTPStage, newQty, action.NewSL); err != nil {
			logger.Error("position_manager: update tp_stage failed", map[string]interface{}{"error": err.Error()})
		}
		logger.Info("position_manager: partial close done", map[string]interface{}{
			"trade_id": action.TradeID, "partial_pnl": partialPnL,
			"close_qty": action.CloseQty, "new_qty": newQty, "tp_stage": action.NewTPStage,
		})

		_ = client.CancelAllOrders(symbol)
		var slErr error
		for attempt := 1; attempt <= 3; attempt++ {
			_, slErr = client.PlaceStopOrder(symbol, closeSide, closePosSide, newQty, action.NewSL)
			if slErr == nil {
				break
			}
			if strings.Contains(slErr.Error(), "109420") || strings.Contains(slErr.Error(), "position not exist") {
				slErr = nil
				break
			}
			if attempt < 3 {
				time.Sleep(500 * time.Millisecond)
			}
		}
		if slErr != nil {
			logger.Error("position_manager: new SL failed after retries", map[string]interface{}{
				"error": slErr.Error(), "trade_id": action.TradeID,
			})
		}

	case "full_close", "kill_switch":
		closeOrder, err := client.PlaceMarketOrder(symbol, closeSide, closePosSide, action.CloseQty)
		if err != nil {
			logger.Error("position_manager: full close failed", map[string]interface{}{
				"error": err.Error(), "trade_id": action.TradeID,
			})
			return
		}
		_ = client.CancelAllOrders(symbol)
		_, _, mid, _ := client.GetPrice(symbol)
		remainPnL := 0.0
		if trade.PositionSide == "LONG" {
			remainPnL = (mid - trade.EntryPrice) * action.CloseQty
		} else {
			remainPnL = (trade.EntryPrice - mid) * action.CloseQty
		}
		if err := database.CloseTrade(ctx, action.TradeID, mid, remainPnL); err != nil {
			logger.Error("position_manager: close trade in DB failed", map[string]interface{}{"error": err.Error()})
		}
		killTracker.Reset(action.TradeID)
		go reconcileClosePnL(client, database, symbol, action.TradeID, closeOrder.OrderID, time.Now(), remainPnL)

		if action.Action == "kill_switch" {
			logger.Info("position_manager: kill switch triggered", map[string]interface{}{
				"trade_id": action.TradeID, "reason": action.Reason, "remain_pnl": remainPnL,
			})
			strat.RecordStop()
		} else {
			logger.Info("position_manager: trade fully closed", map[string]interface{}{
				"trade_id": action.TradeID, "remain_pnl": remainPnL,
			})
			if remainPnL > 0 {
				strat.RecordWin()
			} else if remainPnL < 0 {
				strat.RecordStop()
			}
		}
	}
}

func reconcileClosePnL(client *bingx.Client, database *db.DB, symbol string, tradeID int64, closeOrderID string, closeTime time.Time, fallbackPnL float64) {
	time.Sleep(2 * time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	startMs := closeTime.Add(-1 * time.Minute).UnixMilli()
	endMs := closeTime.Add(1 * time.Minute).UnixMilli()
	orders, err := client.GetOrders(symbol, startMs, endMs)
	if err != nil {
		logger.Warn("reconciler: GetOrders failed", map[string]interface{}{"trade_id": tradeID, "error": err.Error()})
		return
	}
	od := bingx.FindOrderByID(orders, closeOrderID)
	if od == nil {
		logger.Warn("reconciler: close order not found", map[string]interface{}{"trade_id": tradeID, "order_id": closeOrderID})
		return
	}
	realPnL := od.Profit + od.Commission
	delta := realPnL - fallbackPnL
	if delta != 0 {
		if err := database.AddPartialPnL(ctx, tradeID, delta); err != nil {
			logger.Error("reconciler: AddPartialPnL failed", map[string]interface{}{"error": err.Error()})
			return
		}
	}
	if err := database.AppendOrderResult(ctx, tradeID, closeOrderID, "CLOSE", od.Profit, od.Commission, false); err != nil {
		logger.Warn("reconciler: AppendOrderResult failed (metadata only)", map[string]interface{}{"error": err.Error()})
	}
	logger.Info("reconciler: pnl adjusted from BingX", map[string]interface{}{
		"trade_id": tradeID, "real_pnl": realPnL, "delta": delta,
		"profit": od.Profit, "commission": od.Commission,
	})
}

func reconcileEntryFee(client *bingx.Client, database *db.DB, symbol string, tradeID int64, entryOrderID string) {
	time.Sleep(3 * time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	startMs := time.Now().Add(-3 * time.Minute).UnixMilli()
	endMs := time.Now().Add(1 * time.Minute).UnixMilli()
	orders, err := client.GetOrders(symbol, startMs, endMs)
	if err != nil {
		logger.Warn("reconcile_entry: GetOrders failed", map[string]interface{}{"trade_id": tradeID, "error": err.Error()})
		return
	}
	od := bingx.FindOrderByID(orders, entryOrderID)
	if od == nil {
		logger.Warn("reconcile_entry: order not found", map[string]interface{}{"trade_id": tradeID, "order_id": entryOrderID})
		return
	}
	if err := database.AppendOrderResult(ctx, tradeID, entryOrderID, "ENTRY", 0, od.Commission, true); err != nil {
		logger.Error("reconcile_entry: AppendOrderResult failed", map[string]interface{}{"error": err.Error()})
		return
	}
	logger.Info("reconcile_entry: entry fee recorded", map[string]interface{}{
		"trade_id": tradeID, "fee": od.Commission,
	})
}

func logStatus(ctx context.Context, client *bingx.Client, database *db.DB, cfg *config.Config) {
	bal, err := client.GetBalance()
	if err != nil {
		logger.Warn("status: get balance failed", map[string]interface{}{"error": err.Error()})
		return
	}
	_, _, mid, _ := client.GetPrice(cfg.General.Symbol)
	openTrades, _ := database.GetOpenTrades(ctx)
	logger.Info("=== STATUS ===", map[string]interface{}{
		"price":        mid,
		"balance":      bal.Balance,
		"equity":       bal.Equity,
		"unrealized":   bal.UnrealizedProfit,
		"open_trades":  len(openTrades),
		"avail_margin": bal.AvailableMargin,
	})
}
