package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"xauusd-bot/internal/config"
	"xauusd-bot/internal/db"
	"xauusd-bot/internal/logger"
	"xauusd-bot/internal/saxo"
	"xauusd-bot/internal/strategy"
)

func main() {
	configPath := flag.String("config", "configs/xauusd.yaml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		panic("load config: " + err.Error())
	}

	log := logger.New("xauusd-bot", logger.ParseLevel(cfg.LogLevel))
	log.Info("🥇 XAU/USD Trading Bot (T-7 Семён) starting")

	database, err := db.New(cfg.Database, log)
	if err != nil {
		log.Fatal("database: %v", err)
	}
	defer database.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	_ = database.SetState(ctx, "status", "starting")
	_ = database.SetState(ctx, "started_at", time.Now().UTC().Format(time.RFC3339))

	client := saxo.NewClient(cfg.Saxo, database, log)

	balance, err := client.GetBalance(ctx)
	if err != nil {
		log.Error("balance check failed: %v", err)
		balance = 0
	} else {
		log.Info("💰 account balance: €%.2f", balance)
	}

	quote, err := client.GetQuote(ctx)
	if err != nil {
		log.Error("quote check failed: %v", err)
	} else {
		log.Info("📊 XAUUSD: bid=%.2f, ask=%.2f, mid=%.2f, spread=%.2f",
			quote.Bid, quote.Ask, quote.Mid, quote.Ask-quote.Bid)
	}

	var breakoutStrat *strategy.BreakoutStrategy
	if cfg.Breakout.Enabled {
		breakoutStrat = strategy.NewBreakoutStrategy(cfg.Breakout, cfg.Risk, cfg.Saxo, client, database, log)
		log.Info("✅ Slot 1: Asian Range Breakout enabled")
	}

	var scalperStrat *strategy.ScalperStrategy
	if cfg.Scalper.Enabled {
		scalperStrat = strategy.NewScalperStrategy(cfg.Scalper, cfg.Risk, cfg.Saxo, client, database, log)
		scalperStrat.WarmUp(ctx)
		log.Info("✅ Slot 2: EMA Pullback Scalper enabled")
	}

	posMgr := strategy.NewPositionManager(client, database, log)

	cleaner := strategy.NewCleaner(client, database, log)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	_ = database.SetState(ctx, "status", "running")
	log.Info("🥇 T-7 Семён running — dual-slot trading active")

	pollTicker := time.NewTicker(10 * time.Second)
	reportTicker := time.NewTicker(5 * time.Minute)
	cleanupTicker := time.NewTicker(15 * time.Minute)
	defer pollTicker.Stop()
	defer reportTicker.Stop()
	defer cleanupTicker.Stop()

	var lastCandleTime time.Time

	var candleOpen, candleHigh, candleLow, candleClose float64
	var candleTicks int

	for {
		select {
		case <-sigCh:
			log.Info("shutdown signal received")
			_ = database.SetState(context.Background(), "status", "stopped")
			log.Info("🥇 T-7 Семён stopped gracefully")
			return

		case <-ctx.Done():
			return

		case now := <-pollTicker.C:
			func() {
				defer func() {
					if r := recover(); r != nil {
						log.Error("🔥 PANIC in trading loop: %v", r)
					}
				}()

				utcNow := now.UTC()
				today := utcNow.Format("2006-01-02")

				dailyPnL, _ := database.GetDailyPnL(ctx, today)
				if balance > 0 && dailyPnL < 0 {
					lossPct := (-dailyPnL / balance) * 100
					if lossPct >= cfg.Risk.MaxDailyLossPct {
						log.Error("🚨 DAILY LOSS %.2f%% >= %.2f%% — ALL TRADING STOPPED",
							lossPct, cfg.Risk.MaxDailyLossPct)
						_ = database.SetState(ctx, "status", "stopped_daily_limit")
						cancel()
						return
					}
				}

				q, err := client.GetQuote(ctx)
				if err != nil {
					log.Debug("quote error: %v", err)
					return
				}

				if breakoutStrat != nil {
					if err := breakoutStrat.Tick(ctx, q.Bid, q.Ask, q.Mid, utcNow); err != nil {
						log.Error("breakout tick: %v", err)
					}
				}

				candleTime := utcNow.Truncate(5 * time.Minute)
				if candleTicks == 0 || candleTime != lastCandleTime {
					if candleTicks > 0 && !lastCandleTime.IsZero() && candleTime != lastCandleTime {
						log.Info("📊 M5 candle closed: O=$%.2f H=$%.2f L=$%.2f C=$%.2f ticks=%d",
							candleOpen, candleHigh, candleLow, candleClose, candleTicks)
						if scalperStrat != nil {
							scalperStrat.AddCandle(candleOpen, candleHigh, candleLow, candleClose)
							if err := scalperStrat.Tick(ctx, q.Bid, q.Ask, q.Mid, utcNow); err != nil {
								log.Error("scalper tick: %v", err)
							}
						}
						_ = database.UpsertCandle(ctx, "M5", lastCandleTime,
							candleOpen, candleHigh, candleLow, candleClose, candleTicks)
					}
					candleOpen = q.Mid
					candleHigh = q.Mid
					candleLow = q.Mid
					candleClose = q.Mid
					candleTicks = 1
					lastCandleTime = candleTime
				} else {
					if q.Mid > candleHigh {
						candleHigh = q.Mid
					}
					if q.Mid < candleLow {
						candleLow = q.Mid
					}
					candleClose = q.Mid
					candleTicks++
				}

				posMgr.ManagePositions(ctx, q.Bid, q.Ask, q.Mid)

				_ = database.SaveTick(ctx, q.Bid, q.Ask, q.Mid, utcNow)
			}()

		case <-reportTicker.C:
			func() {
				defer func() {
					if r := recover(); r != nil {
						log.Error("🔥 PANIC in report: %v", r)
					}
				}()

				q, err := client.GetQuote(ctx)
				if err != nil {
					return
				}

				bal, _ := client.GetBalance(ctx)
				today := time.Now().UTC().Format("2006-01-02")
				dailyPnL, _ := database.GetDailyPnL(ctx, today)
				dbTrades, _ := database.GetOpenTrades(ctx)

				if len(dbTrades) > 0 {
					saxoPositions, posErr := client.GetParsedPositions(ctx)
					if posErr == nil {
						for _, t := range dbTrades {
							if t.SaxoPositionID == nil || *t.SaxoPositionID == "" {
								continue
							}
							found := false
							for _, p := range saxoPositions {
								if p.PositionID == *t.SaxoPositionID {
									found = true
									break
								}
							}
							if !found {
								var pnl float64
								if t.Direction == "Buy" {
									pnl = (q.Mid - t.EntryPrice) * t.Amount
								} else {
									pnl = (t.EntryPrice - q.Mid) * t.Amount
								}
								_ = database.CloseTrade(ctx, t.ID, q.Mid, pnl)
								log.Info("📊 TRADE CLOSED (SL/TP): %s %s @ $%.2f → ~$%.2f, fallback pnl≈$%.2f (reconciler will overwrite)",
									t.Strategy, t.Direction, t.EntryPrice, q.Mid, pnl)
								go strategy.ReconcileClosePnL(client, database, log, t.ID, t.SaxoPositionID, pnl)
							}
						}
					}
				}

				log.Info("📊 STATUS: XAUUSD=$%.2f, balance=€%.2f, daily_pnl=$%.2f, open_trades=%d",
					q.Mid, bal, dailyPnL, len(dbTrades))
			}()

		case <-cleanupTicker.C:
			func() {
				defer func() {
					if r := recover(); r != nil {
						log.Error("🔥 PANIC in cleanup: %v", r)
					}
				}()
				canceled, orphans, err := cleaner.RunOnce(ctx)
				if err != nil {
					log.Error("🧹 cleanup error: %v", err)
					return
				}
				log.Info("🧹 cleanup tick: canceled=%d ghost stops, detected=%d orphan positions",
					canceled, orphans)
			}()
		}
	}
}

func init() {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "FATAL PANIC: %v\n", r)
			os.Exit(1)
		}
	}()
}
