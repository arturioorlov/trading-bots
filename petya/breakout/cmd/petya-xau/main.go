package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"petya-breakout/internal/bingx"
	"petya-breakout/internal/config"
	"petya-breakout/internal/db"
	"petya-breakout/internal/logger"
	"petya-breakout/internal/strategy"
)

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

	if err := client.SetLeverage(cfg.General.Symbol, "LONG", 3); err != nil {
		logger.Warn("set leverage LONG failed", map[string]interface{}{"error": err.Error()})
	}
	if err := client.SetLeverage(cfg.General.Symbol, "SHORT", 3); err != nil {
		logger.Warn("set leverage SHORT failed", map[string]interface{}{"error": err.Error()})
	}
	logger.Info("leverage set to 3x for LONG and SHORT")

	if err := client.SetMarginType(cfg.General.Symbol, "ISOLATED"); err != nil {
		logger.Warn("set margin type failed (may already be ISOLATED)", map[string]interface{}{"error": err.Error()})
	}

	breakoutStrategy := strategy.NewBreakout(cfg.Breakout)
	scalperStrategy := strategy.NewScalper(cfg.Scalper)
	posManager := strategy.NewPositionManager(cfg.PositionManager)

	ctx := context.Background()
	recentCandles, err := database.GetRecentCandles(ctx, 100)
	if err != nil {
		logger.Warn("warmup: failed to load candles", map[string]interface{}{"error": err.Error()})
	} else if len(recentCandles) > 0 {
		stratCandles := make([]strategy.Candle, len(recentCandles))
		for i, c := range recentCandles {
			stratCandles[i] = strategy.Candle{Open: c.Open, High: c.High, Low: c.Low, Close: c.Close}
		}
		scalperStrategy.WarmUp(stratCandles)
	}

	_ = database.SetState(ctx, "status", "running")
	_ = database.SetState(ctx, "started_at", time.Now().UTC().Format(time.RFC3339))

	var currentCandle *db.Candle
	var candleTickCount int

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

			breakoutSig := breakoutStrategy.OnTick(mid, now)
			handleBreakoutSignal(ctx, breakoutSig, client, database, cfg)

			candleTS := now.Truncate(5 * time.Minute)
			if currentCandle == nil || currentCandle.TS != candleTS {
				if currentCandle != nil {
					if err := database.UpsertCandle(ctx, *currentCandle); err != nil {
						logger.Error("save candle failed", map[string]interface{}{"error": err.Error()})
					}
					spread := ask - bid
					openTrades, _ := database.GetOpenTrades(ctx)
					scalperSig := scalperStrategy.OnCandle(
						strategy.Candle{
							Open: currentCandle.Open, High: currentCandle.High,
							Low: currentCandle.Low, Close: currentCandle.Close,
						},
						now, spread, len(openTrades),
					)
					handleScalperSignal(ctx, scalperSig, client, database, cfg)
				}
				currentCandle = &db.Candle{
					TS: candleTS, Open: mid, High: mid, Low: mid, Close: mid, TickCount: 1,
				}
				candleTickCount = 1
			} else {
				if mid > currentCandle.High {
					currentCandle.High = mid
				}
				if mid < currentCandle.Low {
					currentCandle.Low = mid
				}
				currentCandle.Close = mid
				candleTickCount++
				currentCandle.TickCount = candleTickCount
			}

			openTrades, _ := database.GetOpenTrades(ctx)
			if len(openTrades) > 0 {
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
							})
							_ = database.CloseTrade(ctx, t.ID, exitEst, ghostPnL)
						}
						openTrades = nil
					}
				}
			}

			openTrades, _ = database.GetOpenTrades(ctx)
			for _, t := range openTrades {
				atrVal := 0.0
				if v, ok := t.Metadata["atr"]; ok {
					if f, ok := v.(float64); ok {
						atrVal = f
					}
				}
				mt := strategy.ManagedTrade{
					ID: t.ID, Side: t.PositionSide,
					EntryPrice: t.EntryPrice, Quantity: t.Quantity,
					OrigQuantity: t.OrigQuantity, SLPrice: t.SLPrice,
					ATR: atrVal, TPStage: t.TPStage,
				}
				action := posManager.Check(mt, mid)
				handlePositionAction(ctx, action, &t, client, database, cfg)
			}
		}
	}
}

func handleBreakoutSignal(ctx context.Context, sig *strategy.BreakoutSignal, client *bingx.Client, database *db.DB, cfg *config.Config) {
	if sig == nil || sig.Action == "none" {
		return
	}
	symbol := cfg.General.Symbol

	switch sig.Action {
	case "place_orders":
		bal, err := client.GetBalance()
		if err != nil {
			logger.Error("breakout: get balance failed", map[string]interface{}{"error": err.Error()})
			return
		}
		slDistance := (sig.BuyStop - sig.SellStop) * cfg.Breakout.SLATRMultiplier
		if slDistance <= 0 {
			logger.Error("breakout: invalid SL distance", map[string]interface{}{"sl_distance": slDistance})
			return
		}
		effectiveBal := bal.Balance
		if cfg.General.VirtualBalance > 0 {
			effectiveBal = cfg.General.VirtualBalance
		}
		riskAmount := effectiveBal * cfg.Breakout.RiskPct / 100
		qty := riskAmount / slDistance
		if qty > cfg.Risk.MaxPositionSize {
			qty = cfg.Risk.MaxPositionSize
		}
		maxNotional := effectiveBal * 1.0
		midPrice := (sig.BuyStop + sig.SellStop) / 2
		if qty*midPrice > maxNotional {
			qty = maxNotional / midPrice
			logger.Info("breakout: qty capped by notional limit", map[string]interface{}{
				"capped_qty": qty, "max_notional": maxNotional,
			})
		}
		qty = float64(int(qty*1000)) / 1000
		if qty <= 0 {
			logger.Warn("breakout: calculated qty <= 0, skipping")
			return
		}

		logger.Info("breakout: placing buy stop and sell stop", map[string]interface{}{
			"buy": sig.BuyStop, "sell": sig.SellStop, "qty": qty,
		})
		_, err = client.PlaceOrder(symbol, "BUY", "LONG", "TRIGGER_MARKET", qty, map[string]string{
			"stopPrice": fmt.Sprintf("%.2f", sig.BuyStop),
		})
		if err != nil {
			logger.Error("breakout: place buy stop failed", map[string]interface{}{"error": err.Error()})
		}
		_, err = client.PlaceOrder(symbol, "SELL", "SHORT", "TRIGGER_MARKET", qty, map[string]string{
			"stopPrice": fmt.Sprintf("%.2f", sig.SellStop),
		})
		if err != nil {
			logger.Error("breakout: place sell stop failed", map[string]interface{}{"error": err.Error()})
		}

	case "close_all":
		logger.Info("breakout: closing all positions (end of day)")
		if err := client.CancelAllOrders(symbol); err != nil {
			logger.Error("breakout: cancel orders failed", map[string]interface{}{"error": err.Error()})
		}
		if err := client.CloseAllPositions(symbol); err != nil {
			logger.Error("breakout: close positions failed", map[string]interface{}{"error": err.Error()})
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
	qty := riskAmount / sig.SLDistance
	if qty > cfg.Risk.MaxPositionSize {
		qty = cfg.Risk.MaxPositionSize
	}
	maxNotional := 9500.0
	if cfg.General.Env == "prod-live" {
		maxNotional = 400000.0
	}
	if qty*sig.EntryPrice > maxNotional {
		qty = maxNotional / sig.EntryPrice
		logger.Info("scalper: qty capped by notional limit", map[string]interface{}{
			"capped_qty": qty, "max_notional": maxNotional,
		})
	}
	qty = float64(int(qty*1000)) / 1000
	if qty <= 0 {
		logger.Warn("scalper: calculated qty <= 0, skipping")
		return
	}

	result, err := client.PlaceMarketOrder(symbol, sig.Side, sig.PositionSide, qty)
	if err != nil {
		logger.Error("scalper: place order failed", map[string]interface{}{"error": err.Error()})
		return
	}

	atr := sig.ATR
	tp1 := sig.EntryPrice + atr*cfg.PositionManager.TP1ATRMult
	tp2 := sig.EntryPrice + atr*cfg.PositionManager.TP2ATRMult
	tp3 := sig.EntryPrice + atr*cfg.PositionManager.TP3ATRMult
	if sig.PositionSide == "SHORT" {
		tp1 = sig.EntryPrice - atr*cfg.PositionManager.TP1ATRMult
		tp2 = sig.EntryPrice - atr*cfg.PositionManager.TP2ATRMult
		tp3 = sig.EntryPrice - atr*cfg.PositionManager.TP3ATRMult
	}

	trade := &db.Trade{
		Strategy:     "scalper",
		Symbol:       symbol,
		Side:         sig.Side,
		PositionSide: sig.PositionSide,
		EntryPrice:   sig.EntryPrice,
		Quantity:     qty,
		OrigQuantity: qty,
		SLPrice:      sig.SLPrice,
		TP1Price:     tp1,
		TP2Price:     tp2,
		TP3Price:     tp3,
		Status:       "open",
		OrderID:      result.OrderID,
		Metadata:     map[string]interface{}{"atr": atr, "ema20": sig.EMAFast, "ema50": sig.EMASlow, "rsi": sig.RSI},
		OpenedAt:     time.Now().UTC(),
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
		"sl": sig.SLPrice, "tp1": tp1, "tp2": tp2, "tp3": tp3,
		"order_id": result.OrderID,
	})
}

func handlePositionAction(ctx context.Context, action *strategy.PositionAction, trade *db.Trade, client *bingx.Client, database *db.DB, cfg *config.Config) {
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
		_, err := client.PlaceMarketOrder(symbol, closeSide, closePosSide, action.CloseQty)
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

		newQty := trade.Quantity - action.CloseQty
		if err := database.UpdateTradeTPStage(ctx, action.TradeID, action.NewTPStage, newQty, action.NewSL); err != nil {
			logger.Error("position_manager: update trade failed", map[string]interface{}{"error": err.Error()})
		}

		logger.Info("position_manager: partial close done", map[string]interface{}{
			"trade_id": action.TradeID, "partial_pnl": partialPnL, "close_qty": action.CloseQty,
			"new_qty": newQty, "tp_stage": action.NewTPStage,
		})

		_ = client.CancelAllOrders(symbol)
		_, err = client.PlaceStopOrder(symbol, closeSide, closePosSide, newQty, action.NewSL)
		if err != nil {
			logger.Error("position_manager: new SL failed after partial close", map[string]interface{}{"error": err.Error()})
		}

	case "full_close":
		_, err := client.PlaceMarketOrder(symbol, closeSide, closePosSide, action.CloseQty)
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
		logger.Info("position_manager: trade fully closed", map[string]interface{}{
			"trade_id": action.TradeID, "remain_pnl": remainPnL,
		})
	}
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
		"price":         mid,
		"balance":       bal.Balance,
		"equity":        bal.Equity,
		"unrealized":    bal.UnrealizedProfit,
		"open_trades":   len(openTrades),
		"avail_margin":  bal.AvailableMargin,
	})
}
