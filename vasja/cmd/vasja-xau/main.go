package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"vasja-xau/internal/bingx"
	"vasja-xau/internal/config"
	"vasja-xau/internal/db"
	"vasja-xau/internal/logger"
	"vasja-xau/internal/strategy"
)

func main() {
	cfgPath := flag.String("config", "configs/vasja-xau.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "FATAL: load config: %s\n", err)
		os.Exit(1)
	}

	logger.Info("vasja-xau starting", map[string]interface{}{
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

	baseURLs := cfg.BingX.GetBaseURLs(cfg.General.Env)
	client := bingx.NewClient(apiKey, secretKey, baseURLs, cfg.BingX.TimeoutSec, cfg.BingX.RecvWindow)

	bal, err := client.GetBalance()
	if err != nil {
		logger.Error("BingX connection test failed", map[string]interface{}{"error": err.Error()})
		os.Exit(1)
	}
	logger.Info("BingX connected", map[string]interface{}{
		"env": cfg.General.Env, "balance": bal.Balance, "equity": bal.Equity,
	})

	leverage := cfg.General.Leverage
	if leverage <= 0 {
		leverage = 3
	}
	if err := client.SetLeverage(cfg.General.Symbol, "LONG", leverage); err != nil {
		logger.Warn("set leverage LONG failed", map[string]interface{}{"error": err.Error()})
	}
	if err := client.SetLeverage(cfg.General.Symbol, "SHORT", leverage); err != nil {
		logger.Warn("set leverage SHORT failed", map[string]interface{}{"error": err.Error()})
	}
	logger.Info(fmt.Sprintf("leverage set to %dx for LONG and SHORT", leverage))

	if err := client.SetMarginType(cfg.General.Symbol, "ISOLATED"); err != nil {
		logger.Warn("set margin type failed (may already be ISOLATED)", map[string]interface{}{"error": err.Error()})
	}

	if err := client.CancelAllOrders(cfg.General.Symbol); err != nil {
		logger.Warn("startup: cancel all orders failed", map[string]interface{}{"error": err.Error()})
	} else {
		logger.Info("startup: cancelled all pending orders")
	}

	priceScale := cfg.General.GetPriceScale()
	scalperStrategy := strategy.NewScalper(cfg.Scalper, priceScale)
	posManager := strategy.NewPositionManager(cfg.PositionManager)
	pauseChecker := strategy.NewPauseChecker(cfg.Pause)

	ctx := context.Background()
	warmupCount := 60
	klines, klErr := client.GetKlines(cfg.General.Symbol, "1h", warmupCount)
	if klErr != nil {
		logger.Warn("warmup: GetKlines failed", map[string]interface{}{"error": klErr.Error()})
	} else if len(klines) > 0 {
		closedKlines := make([]bingx.Kline, 0, len(klines))
		for i := len(klines) - 1; i >= 0; i-- {
			closedKlines = append(closedKlines, klines[i])
		}
		nowMs := time.Now().UnixMilli()
		for len(closedKlines) > 0 && closedKlines[len(closedKlines)-1].CloseTime > nowMs {
			closedKlines = closedKlines[:len(closedKlines)-1]
		}
		stratCandles := make([]strategy.Candle, len(closedKlines))
		for i, k := range closedKlines {
			stratCandles[i] = strategy.Candle{
				Open: k.Open, High: k.High, Low: k.Low, Close: k.Close, Volume: k.Volume,
			}
		}
		scalperStrategy.WarmUp(stratCandles)
	}

	_ = database.SetState(ctx, "status", "running")
	_ = database.SetState(ctx, "started_at", time.Now().UTC().Format(time.RFC3339))

	openTradesStartup, _ := database.GetOpenTrades(ctx)
	for _, t := range openTradesStartup {
		if t.SLPrice > 0 {
			slSide := "SELL"
			slPosSide := "LONG"
			if t.PositionSide == "SHORT" {
				slSide = "BUY"
				slPosSide = "SHORT"
			}
			_, slErr := client.PlaceStopOrder(cfg.General.Symbol, slSide, slPosSide, t.Quantity, t.SLPrice)
			if slErr != nil {
				logger.Error("startup: SL repair failed", map[string]interface{}{
					"trade_id": t.ID, "sl": t.SLPrice, "qty": t.Quantity, "error": slErr.Error(),
				})
			} else {
				logger.Info("startup: SL repaired", map[string]interface{}{
					"trade_id": t.ID, "sl": t.SLPrice, "qty": t.Quantity, "side": t.PositionSide,
				})
			}
		}
	}

	lastProcessedH1 := time.Now().UTC().Truncate(time.Hour)

	ticker := time.NewTicker(time.Duration(cfg.General.PollIntervalSec) * time.Second)
	logTicker := time.NewTicker(time.Duration(cfg.General.LogIntervalSec) * time.Second)
	defer ticker.Stop()
	defer logTicker.Stop()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	logger.Info("main loop started", map[string]interface{}{
		"poll_sec": cfg.General.PollIntervalSec,
		"symbol":   cfg.General.Symbol,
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

			currentH1 := now.Truncate(time.Hour)
			if currentH1.After(lastProcessedH1) {
				lastProcessedH1 = currentH1

				kls, kErr := client.GetKlines(cfg.General.Symbol, "1h", 3)
				if kErr != nil {
					logger.Error("h1 fetch failed", map[string]interface{}{"error": kErr.Error()})
				} else if len(kls) > 0 {
					var closed bingx.Kline
					nowMs := now.UnixMilli()
					for _, k := range kls {
						if k.CloseTime <= nowMs {
							closed = k
							break
						}
					}
					if closed.CloseTime > 0 {
						spread := ask - bid
						openTrades, _ := database.GetOpenTrades(ctx)

						newCandle := strategy.Candle{
							Open: closed.Open, High: closed.High, Low: closed.Low,
							Close: closed.Close, Volume: closed.Volume,
						}

						paused, reason := pauseChecker.IsPaused(now, 0)
						if paused {
							logger.Info("scalper: paused, skipping H1 candle", map[string]interface{}{
								"reason": reason, "h1_close": closed.Close,
							})
						} else {
							scalperSig := scalperStrategy.OnCandle(newCandle, now, spread, len(openTrades))
							handleScalperSignal(ctx, scalperSig, client, database, cfg)
						}

						logger.Info("h1 candle processed", map[string]interface{}{
							"open": closed.Open, "high": closed.High, "low": closed.Low,
							"close": closed.Close, "volume": closed.Volume,
						})
					}
				}
			}

			openTrades, _ := database.GetOpenTrades(ctx)
			if len(openTrades) > 0 {
				hasRecentTrade := false
				for _, t := range openTrades {
					if now.Sub(t.OpenedAt) < 60*time.Second {
						hasRecentTrade = true
						break
					}
				}
				if !hasRecentTrade {
					positions, posErr := client.GetPositions(cfg.General.Symbol)
					if posErr == nil {
						hasPosition := false
						for _, p := range positions {
							if p.PositionAmt != 0 {
								hasPosition = true
								break
							}
						}
						if !hasPosition {
							for _, t := range openTrades {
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
								logger.Warn("sync: ghost trade detected, closing in DB", map[string]interface{}{
									"trade_id": t.ID, "strategy": t.Strategy, "side": t.PositionSide,
									"est_pnl": ghostPnL, "exit_est": exitEst,
									"age_sec": int(now.Sub(t.OpenedAt).Seconds()),
								})
								_ = database.CloseTrade(ctx, t.ID, exitEst, ghostPnL)
								if t.TPStage == 0 {
									scalperStrategy.RecordStop()
								} else {
									scalperStrategy.RecordWin()
								}
							}
							openTrades = nil
						}
					}
				}
			}

			openTrades, _ = database.GetOpenTrades(ctx)
			for _, t := range openTrades {
				mt := strategy.ManagedTrade{
					ID:           t.ID,
					Side:         t.PositionSide,
					EntryPrice:   t.EntryPrice,
					Quantity:     t.Quantity,
					OrigQuantity: t.OrigQuantity,
					SLPrice:      t.SLPrice,
					TP1Price:     t.TP1Price,
					TP2Price:     t.TP2Price,
					TPStage:      t.TPStage,
				}
				action := posManager.Check(mt, mid)
				handlePositionAction(ctx, action, &t, client, database, cfg, scalperStrategy)
			}
		}
	}
}

func handleScalperSignal(ctx context.Context, sig *strategy.ScalperSignal, client *bingx.Client, database *db.DB, cfg *config.Config) {
	if sig == nil || sig.Action == "none" {
		return
	}
	symbol := cfg.General.Symbol

	bal, err := client.GetBalance()
	if err != nil {
		logger.Error("scalper: get balance failed", map[string]interface{}{"error": err.Error()})
		return
	}
	effectiveBalance := bal.Balance
	if cfg.General.VirtualBalance > 0 {
		effectiveBalance = cfg.General.VirtualBalance
	}
	riskAmount := effectiveBalance * cfg.Scalper.RiskPct / 100
	if sig.SLDistance <= 0 {
		logger.Error("scalper: invalid SL distance", map[string]interface{}{"sl_dist": sig.SLDistance})
		return
	}
	qty := riskAmount / sig.SLDistance
	if cfg.Risk.MaxPositionSize > 0 && qty > cfg.Risk.MaxPositionSize {
		qty = cfg.Risk.MaxPositionSize
	}

	maxNotional := effectiveBalance * float64(cfg.General.Leverage) * 0.95
	if cfg.General.Env == "prod-live" {
		maxNotional = 400000.0
	}
	if qty*sig.EntryPrice > maxNotional {
		qty = maxNotional / sig.EntryPrice
		logger.Info("scalper: qty capped by notional limit", map[string]interface{}{
			"capped_qty": qty, "max_notional": maxNotional,
		})
	}
	qtyMult := math.Pow10(cfg.General.GetQtyPrecision())
	qty = math.Floor(qty*qtyMult) / qtyMult
	if qty <= 0 {
		logger.Warn("scalper: calculated qty <= 0, skipping")
		return
	}

	result, err := client.PlaceMarketOrder(symbol, sig.Side, sig.PositionSide, qty)
	if err != nil {
		logger.Error("scalper: place order failed", map[string]interface{}{"error": err.Error()})
		return
	}

	trade := &db.Trade{
		Strategy:     "mr_scalper",
		Symbol:       symbol,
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
			"bb_lower":  sig.BBLower,
			"bb_middle": sig.BBMiddle,
			"bb_upper":  sig.BBUpper,
			"bbw":       sig.BBW,
			"rsi":       sig.RSI,
			"stoch_rsi": sig.StochRSI,
			"vol_ratio": sig.VolRatio,
		},
		OpenedAt: time.Now().UTC(),
	}
	if err := database.InsertTrade(ctx, trade); err != nil {
		logger.Error("scalper: save trade failed", map[string]interface{}{"error": err.Error()})
	}

	slSide := "SELL"
	slPosSide := "LONG"
	if sig.PositionSide == "SHORT" {
		slSide = "BUY"
		slPosSide = "SHORT"
	}
	_, err = client.PlaceStopOrder(symbol, slSide, slPosSide, qty, sig.SLPrice)
	if err != nil {
		logger.Error("scalper: CRITICAL — SL order failed, emergency close!", map[string]interface{}{"error": err.Error()})
		_ = client.CloseAllPositions(symbol)
	}

	logger.Info("scalper: trade opened", map[string]interface{}{
		"side": sig.Side, "qty": qty, "entry": sig.EntryPrice,
		"sl": sig.SLPrice, "tp1": sig.TP1Price, "tp2": sig.TP2Price,
		"order_id": result.OrderID,
	})
}

func handlePositionAction(ctx context.Context, action *strategy.PositionAction, trade *db.Trade, client *bingx.Client, database *db.DB, cfg *config.Config, scalper *strategy.ScalperState) {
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
				logger.Warn("position_manager: position gone (SL hit?), marking closed in DB", map[string]interface{}{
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
				if trade.TPStage == 0 {
					scalper.RecordStop()
				} else {
					scalper.RecordWin()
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
			logger.Error("position_manager: add partial pnl failed", map[string]interface{}{"error": err.Error()})
		}
		go reconcileClosePnL(client, database, symbol, action.TradeID, closeOrder.OrderID, time.Now(), partialPnL)

		newQty := trade.Quantity - action.CloseQty
		if err := database.UpdateTradeTPStage(ctx, action.TradeID, action.NewTPStage, newQty, action.NewSL); err != nil {
			logger.Error("position_manager: update trade failed", map[string]interface{}{"error": err.Error()})
		}

		logger.Info("position_manager: partial close done", map[string]interface{}{
			"trade_id": action.TradeID, "partial_pnl": partialPnL, "close_qty": action.CloseQty,
			"new_qty": newQty, "tp_stage": action.NewTPStage,
		})

		_ = client.CancelAllOrders(symbol)
		var slErr error
		_, slErr = client.PlaceClosePositionStop(symbol, closeSide, closePosSide, action.NewSL)
		if slErr != nil {
			logger.Warn("position_manager: closePosition SL failed, falling back to qty-based SL", map[string]interface{}{
				"error": slErr.Error(), "trade_id": action.TradeID,
			})
			_, slErr = client.PlaceStopOrder(symbol, closeSide, closePosSide, newQty, action.NewSL)
		}
		if slErr != nil {
			if strings.Contains(slErr.Error(), "109420") || strings.Contains(slErr.Error(), "position not exist") {
				logger.Warn("position_manager: position gone before new SL placed, skipping", map[string]interface{}{
					"trade_id": action.TradeID,
				})
			} else {
				logger.Error("position_manager: new SL failed after partial close", map[string]interface{}{
					"error": slErr.Error(), "trade_id": action.TradeID,
				})
			}
		} else {
			logger.Info("position_manager: new SL placed", map[string]interface{}{
				"trade_id": action.TradeID, "new_sl": action.NewSL,
			})
		}

	case "full_close":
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
		go reconcileClosePnL(client, database, symbol, action.TradeID, closeOrder.OrderID, time.Now(), remainPnL)
		scalper.RecordWin()
		logger.Info("position_manager: trade fully closed", map[string]interface{}{
			"trade_id": action.TradeID, "remain_pnl": remainPnL,
		})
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
		logger.Warn("reconciler: GetOrders failed", map[string]interface{}{
			"trade_id": tradeID, "order_id": closeOrderID, "error": err.Error(),
		})
		return
	}
	od := bingx.FindOrderByID(orders, closeOrderID)
	if od == nil {
		logger.Warn("reconciler: close order not found in window", map[string]interface{}{
			"trade_id": tradeID, "order_id": closeOrderID, "n_orders": len(orders),
		})
		return
	}
	realPnL := od.Profit + od.Commission
	delta := realPnL - fallbackPnL
	if delta == 0 {
		return
	}
	if err := database.AddPartialPnL(ctx, tradeID, delta); err != nil {
		logger.Error("reconciler: AddPartialPnL failed", map[string]interface{}{
			"trade_id": tradeID, "error": err.Error(),
		})
		return
	}
	logger.Info("reconciler: pnl adjusted from BingX", map[string]interface{}{
		"trade_id":     tradeID,
		"close_order":  closeOrderID,
		"fallback_pnl": fallbackPnL,
		"real_pnl":     realPnL,
		"delta":        delta,
		"profit":       od.Profit,
		"commission":   od.Commission,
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
