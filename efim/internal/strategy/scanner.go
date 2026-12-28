package strategy

import (
	"context"
	"fmt"
	"time"

	"example.com/trading-bots/momentum/internal/bingx"
	"example.com/trading-bots/momentum/internal/coinalyze"
	"example.com/trading-bots/momentum/internal/db"
	"example.com/trading-bots/momentum/internal/logger"
)

// Notifier is the minimal interface the scanner needs to surface lifecycle
// events to the user. Phase 3 (Task 20) supplies the real Telegram impl in
// `internal/notify`. Until then, NoopNotifier{} (or any stub) plugs in.
//
// The interface lives here (not in `internal/notify`) for two reasons:
//  1. Phase 3 hasn't built the package yet — we don't want a forward import.
//  2. Avoiding a dedicated package keeps the dep graph shallow:
//     scanner → notify  becomes  notify → scanner (event types).
//     With the interface in scanner, `internal/notify` will only define the
//     concrete types/structs and import scanner for the interface to implement.
//
// Phase 3 should:
//   - move TradeOpenedEvent etc into `internal/notify`
//   - add `notify.Telegram` implementing this Notifier interface
//   - have main.go construct `notify.NewTelegram(cfg)` and pass it here.
type Notifier interface {
	TradeOpened(TradeOpenedEvent)
	TPHit(TPHitEvent)
	BEMove(BEMoveEvent)
	TradeClosed(TradeClosedEvent)
	RiskStateChange(RiskStateChangeEvent)
	DailySummary(DailySummaryEvent)
	Errorf(format string, args ...any)
}

// Lifecycle events. Phase 3 will pull these into `internal/notify` and
// import them back here; they live here today to keep Phase 2 buildable.
type TradeOpenedEvent struct {
	Symbol                    string
	Entry, Qty, SL            float64
	TP1, TP2, TP3             float64
	RiskPct                   float64
	OIDeltaPct, VolRatio, Mom float64
}

type TPHitEvent struct {
	Symbol      string
	Stage       int
	Price       float64
	ClosePct    int
	RealizedPnL float64
}

type BEMoveEvent struct {
	Symbol string
	NewSL  float64
	Reason string
}

type TradeClosedEvent struct {
	Symbol      string
	Reason      string
	ExitPrice   float64
	RealizedPnL float64
}

type RiskStateChangeEvent struct {
	From, To            string
	RiskPct             float64
	OpenPositions       int
	DailyRealizedPnLPct float64
	ConsecutiveSL       int
}

type DailySummaryEvent struct {
	Date          string // YYYY-MM-DD
	TradesCount   int
	WinRate       float64
	RealizedPnL   float64
	OpenPositions int
	Equity        float64
}

// NoopNotifier is a do-nothing impl, useful before Phase 3.
type NoopNotifier struct{}

func (NoopNotifier) TradeOpened(TradeOpenedEvent)         {}
func (NoopNotifier) TPHit(TPHitEvent)                     {}
func (NoopNotifier) BEMove(BEMoveEvent)                   {}
func (NoopNotifier) TradeClosed(TradeClosedEvent)         {}
func (NoopNotifier) RiskStateChange(RiskStateChangeEvent) {}
func (NoopNotifier) DailySummary(DailySummaryEvent)       {}
func (NoopNotifier) Errorf(string, ...any)                {}

// ScannerConfig is the bundled per-scanner config. It's a flat struct of the
// already-converted strategy.* configs (so main.go does the YAML→strategy

type ScannerConfig struct {
	Whitelist              []string
	Momentum               MomentumConfig
	PosMgr                 PosMgrConfig
	Portfolio              PortfolioConfig
	MaxConcurrentPositions int
	VirtualBalance         float64
	Leverage               int
	DryRun                 bool
}

// Scanner is the SHARK strategy main loop. It scans the whitelist
// sequentially each tick, evaluates setups, opens positions according to the
// risk ladder, and manages existing positions through the phased-exit
// cascade.
//
// Concurrency: a single goroutine drives Run; daily summary runs in a
// sibling goroutine. State transitions are guarded by re-snapping after each
// open so the position count is fresh for the next iteration.
type Scanner struct {
	lastCoinalyzeWarnAt time.Time
	cfg                 ScannerConfig
	bingx               *bingx.Client
	coinalyze           *coinalyze.Client
	db                  *db.DB
	notify              Notifier
	pollEvery           time.Duration

	// in-memory position state; persisted to DB on transitions.
	posPeak     map[string]float64 // symbol → highest mid price seen since open
	posStage    map[string]int     // symbol → TP stage (0/1/2)
	posLastSL   map[string]float64 // symbol → last SL price applied to exchange (for dedup of MOVE_SL actions and BEMove notifications)
	posAccumPnL map[string]float64 // symbol → accumulated realized PnL from partial closes (TP1, TP2)

	// last risk state — used to detect transitions.
	lastRiskState string
}

// NewScanner constructs a Scanner. `notify` MAY be nil; a NoopNotifier is
// substituted automatically.
func NewScanner(cfg ScannerConfig, b *bingx.Client, co *coinalyze.Client, d *db.DB, n Notifier, pollSec int) *Scanner {
	if n == nil {
		n = NoopNotifier{}
	}
	if pollSec <= 0 {
		pollSec = 60
	}
	return &Scanner{
		cfg:         cfg,
		bingx:       b,
		coinalyze:   co,
		db:          d,
		notify:      n,
		pollEvery:   time.Duration(pollSec) * time.Second,
		posPeak:     make(map[string]float64),
		posStage:    make(map[string]int),
		posLastSL:   make(map[string]float64),
		posAccumPnL: make(map[string]float64),
	}
}

// Run blocks until ctx is cancelled. Each tick the scanner snapshots,
// scans every whitelisted symbol, opens setups (subject to risk state),
// and manages existing positions. Daily summaries run in a sibling goroutine.
func (s *Scanner) Run(ctx context.Context) error {
	logger.Info("scanner.start", map[string]interface{}{
		"whitelist_size": len(s.cfg.Whitelist),
		"dry_run":        s.cfg.DryRun,
		"poll_every":     s.pollEvery.String(),
	})

	go s.dailySummaryLoop(ctx)

	t := time.NewTicker(s.pollEvery)
	defer t.Stop()
	s.tick(ctx) // run immediately at start
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
			s.tick(ctx)
		}
	}
}

// tick is one scanner pass. Order: snapshot → maybe-log-risk → refresh OI →
// evaluate symbols → open positions (subject to risk) → manage open positions.
func (s *Scanner) tick(ctx context.Context) {
	s.reconcileClosedTrades(ctx)
	snap, err := s.snapshot(ctx)
	if err != nil {
		logger.Error("snapshot.failed", map[string]interface{}{"error": err.Error()})
		return
	}

	state, riskPct := ComputeRiskState(s.cfg.Portfolio, snap)
	s.maybeLogRiskTransition(ctx, state, riskPct, snap)

	// Publish current SHARK state to bot_state so the dashboard has fresh
	// telemetry (without this the dashboard reads stale keys from the old
	// XAUT scalper and shows month-old values).
	nowStr := time.Now().UTC().Format(time.RFC3339)
	_ = s.db.SetState(ctx, "last_scan_at", nowStr)
	_ = s.db.SetState(ctx, "risk_state", state)
	_ = s.db.SetState(ctx, "risk_pct", fmt.Sprintf("%.2f", riskPct))
	_ = s.db.SetState(ctx, "open_positions", fmt.Sprintf("%d", len(snap.OpenPositions)))
	_ = s.db.SetState(ctx, "whitelist_size", fmt.Sprintf("%d", len(s.cfg.Whitelist)))

	// Refresh OI for the whole whitelist in one batched call.
	oiNow, err := s.coinalyze.OI(ctx, s.cfg.Whitelist)
	if err != nil {
		// Coinalyze 429s are normal/transient at our request rate — log only
		// once per 5 min to avoid filling the dashboard logs view with noise.
		if time.Since(s.lastCoinalyzeWarnAt) >= 5*time.Minute {
			logger.Warn("coinalyze.failed", map[string]interface{}{"error": err.Error()})
			s.lastCoinalyzeWarnAt = time.Now()
		}
		_ = s.db.SetState(ctx, "coinalyze_ok", "false")
	} else {
		_ = s.db.SetState(ctx, "coinalyze_ok", "true")
	}
	for sym, p := range oiNow {
		_ = s.db.InsertOI(ctx, sym, p.Value, nil, time.UnixMilli(p.UpdateMs))
	}

	// Evaluate each symbol; collect setups that fired.
	type setupQ struct {
		Symbol string
		Result MomentumResult
	}
	var queue []setupQ
	for _, sym := range s.cfg.Whitelist {
		res := s.evalSymbol(ctx, sym, snap)
		s.persistScan(ctx, res)
		if res.SetupFired {
			queue = append(queue, setupQ{sym, res})
			// Surface last fired setup to dashboard.
			_ = s.db.SetState(ctx, "last_setup_at", time.Now().UTC().Format(time.RFC3339))
			_ = s.db.SetState(ctx, "last_setup_symbol", sym)
		}
	}

	// Open positions according to risk state and concurrent limit.
	for _, st := range queue {
		if len(snap.OpenPositions) >= s.cfg.MaxConcurrentPositions {
			logger.Info("setup.skipped.positions_full", map[string]interface{}{"symbol": st.Symbol})
			break
		}
		if riskPct == 0 {
			logger.Info("setup.skipped.cooldown", map[string]interface{}{"symbol": st.Symbol, "state": state})
			break
		}
		if recent, _ := s.db.HasRecentTradeWithin(ctx, st.Symbol, time.Duration(s.cfg.Momentum.RecentlyTradedWindowHours)*time.Hour); recent {
			logger.Info("setup.skipped.recently_traded", map[string]interface{}{"symbol": st.Symbol})
			continue
		}
		if err := s.openPosition(ctx, st.Symbol, st.Result, riskPct, snap); err != nil {
			logger.Error("open.failed", map[string]interface{}{"symbol": st.Symbol, "error": err.Error()})
			s.notify.Errorf("open_failed: %s: %v", st.Symbol, err)
			continue
		}
		// re-snap so the next iteration sees the new position count.
		snap, _ = s.snapshot(ctx)
	}

	// Manage existing positions.
	for _, pos := range snap.OpenPositions {
		s.managePosition(ctx, pos)
	}
}

// evalSymbol fetches H1 candles + OI delta + spread for one symbol and runs
// the momentum Eval. Errors are encoded as MomentumResult.SkipReason so
// scan_log retains the audit trail.
func (s *Scanner) evalSymbol(ctx context.Context, sym string, _ Snapshot) MomentumResult {
	klines, err := s.bingx.GetKlines(sym, "1h", 100)
	if err != nil {
		return MomentumResult{Symbol: sym, SkipReason: "candles_error"}
	}
	candles := make([]Candle, len(klines))
	for i, k := range klines {
		candles[i] = Candle{
			OpenTime: time.UnixMilli(k.OpenTime),
			Open:     k.Open,
			High:     k.High,
			Low:      k.Low,
			Close:    k.Close,
			Volume:   k.Volume,
		}
	}

	oiDelta, _ := s.db.OIDeltaPctSince(ctx, sym, time.Duration(s.cfg.Momentum.OIWindowMinutes)*time.Minute)

	bt, err := s.bingx.GetBookTicker(sym)
	if err != nil {
		return MomentumResult{Symbol: sym, SkipReason: "ticker_error"}
	}
	mid := (bt.AskPrice + bt.BidPrice) / 2
	spread := 0.0
	if mid > 0 {
		spread = (bt.AskPrice - bt.BidPrice) / mid * 100
	}

	funding, _ := s.bingx.FundingRate(ctx, sym)

	in := MomentumInput{
		Symbol:      sym,
		Candles:     candles,
		OIDeltaPct:  oiDelta,
		Spread:      spread,
		FundingRate: funding,
		Now:         time.Now().UTC(),
	}
	return Eval(s.cfg.Momentum, in)
}

// persistScan writes the scan_log row for this symbol-tick.
func (s *Scanner) persistScan(ctx context.Context, res MomentumResult) {
	above := res.AboveEMA50
	oi := res.OIDeltaPct
	vr := res.VolumeRatio
	mp := res.MomentumPct
	sp := res.SpreadPct
	_ = s.db.InsertScanLog(ctx, db.ScanLogEntry{
		Symbol:      res.Symbol,
		SetupFired:  res.SetupFired,
		SkipReason:  res.SkipReason,
		OIDeltaPct:  &oi,
		VolumeRatio: &vr,
		MomentumPct: &mp,
		AboveEMA50:  &above,
		SpreadPct:   &sp,
		DryRun:      s.cfg.DryRun,
	})
}

// reconcileClosedTrades detects positions that closed on the exchange (via SL,
// TP, or BE-move STOP_MARKET fill) but are still status='open' in our DB.
// For each phantom-open trade, fetches the symbol's recent order history,
// finds the closing fill, and writes the proper exit_price + closed_reason.
//
// This is the safety net for the "BE-move closes position on exchange but DB
// stays open" pattern observed with ONDO #72, AAVE #73, and TIA #74.
//
// Called once per tick before snapshot — keeps the open-trades set accurate
// for downstream logic.
func (s *Scanner) reconcileClosedTrades(ctx context.Context) {
	openTrades, err := s.db.GetOpenTrades(ctx)
	if err != nil || len(openTrades) == 0 {
		return
	}
	positions, err := s.bingx.GetPositions("")
	if err != nil {
		return
	}
	active := map[string]bool{}
	for _, p := range positions {
		if p.PositionSide == "LONG" && float64(p.PositionAmt) > 0 {
			active[p.Symbol] = true
		}
	}
	for _, t := range openTrades {
		if t.Strategy != "shark_momentum" {
			continue // skip legacy XAUT trades
		}
		if active[t.Symbol] {
			continue // still open on exchange
		}
		// Position is closed on exchange. Find the closing fill.
		startMs := t.OpenedAt.UnixMilli()
		endMs := time.Now().UnixMilli()
		orders, err := s.bingx.GetOrders(t.Symbol, startMs, endMs)
		if err != nil {
			continue
		}
		var lastFill *bingx.OrderDetail
		for i := range orders {
			o := &orders[i]
			if o.Status != "FILLED" || o.Side != "SELL" || o.PositionSide != "LONG" || o.Type == "MARKET" {
				continue
			}
			if lastFill == nil || o.UpdateTime > lastFill.UpdateTime {
				lastFill = o
			}
		}
		if lastFill == nil {
			continue // can't determine yet — try next tick
		}
		exitPrice := float64(lastFill.AvgPrice)
		reason := "manual"
		switch lastFill.Type {
		case "STOP_MARKET":
			// Detect BE-move: stopPrice within 0.2% of entry → break-even close.
			// Otherwise initial SL (or moved SL after TP1).
			reason = "sl"
			if t.EntryPrice > 0 {
				diff := exitPrice - t.EntryPrice
				if diff < 0 {
					diff = -diff
				}
				if diff/t.EntryPrice < 0.002 {
					reason = "be"
				}
			}
		case "TAKE_PROFIT_MARKET":
			// Map by stopPrice ratio against entry: tp1 ~13%, tp2 ~26%, tp3 ~40%.
			if t.EntryPrice > 0 {
				ratio := exitPrice/t.EntryPrice - 1.0
				switch {
				case ratio >= 0.35:
					reason = "tp3"
				case ratio >= 0.22:
					reason = "tp2"
				default:
					reason = "tp1"
				}
			} else {
				reason = "tp1"
			}
		}
		// pnl_local = (exit - entry) * qty (LONG)
		pnl := (exitPrice - t.EntryPrice) * t.Quantity
		if err := s.db.MarkTradeClosed(ctx, t.ID, reason, exitPrice, pnl, nil); err != nil {
			logger.Error("reconcile.mark_closed_failed", map[string]interface{}{
				"trade_id": t.ID, "symbol": t.Symbol, "err": err.Error(),
			})
			continue
		}
		logger.Info("reconcile.trade_closed", map[string]interface{}{
			"trade_id": t.ID, "symbol": t.Symbol,
			"exit_price": exitPrice, "reason": reason, "pnl": pnl,
		})
	}
}

// snapshot pulls the current portfolio state from BingX (positions) + DB
// (PnL/streak). For dry-run we skip exchange calls and return an empty snap.
func (s *Scanner) snapshot(ctx context.Context) (Snapshot, error) {
	if s.cfg.DryRun {
		return Snapshot{}, nil
	}

	allPositions, err := s.bingx.GetPositions("")
	if err != nil {
		return Snapshot{}, fmt.Errorf("get positions: %w", err)
	}
	openedAtMap := map[string]int64{}
	if dbTrades, errT := s.db.GetOpenTrades(ctx); errT == nil {
		for _, t := range dbTrades {
			openedAtMap[t.Symbol] = t.OpenedAt.Unix()
		}
	}

	var open []OpenPosition
	for _, p := range allPositions {
		if p.PositionSide != "LONG" || p.PositionAmt == 0 {
			continue
		}
		stage := s.posStage[p.Symbol]
		peak := s.posPeak[p.Symbol]
		if peak < float64(p.AvgPrice) {
			peak = float64(p.AvgPrice)
		}
		oa, ok := openedAtMap[p.Symbol]
		if !ok {
			oa = time.Now().Unix()
		}
		open = append(open, OpenPosition{
			Symbol:        p.Symbol,
			EntryPrice:    float64(p.AvgPrice),
			Quantity:      float64(p.PositionAmt),
			UnrealizedPnL: float64(p.UnrealizedProfit),
			OpenedAt:      oa,
			TPStage:       stage,
			PeakPrice:     peak,
		})
	}

	// Daily realized PnL via BingX income — sum across whitelist.
	var dailyPnL float64
	for _, sym := range s.cfg.Whitelist {
		v, err := s.bingx.DailyRealizedPnLNet(sym)
		if err == nil {
			dailyPnL += v
		}
	}
	// As %: assume virtual balance is the denominator.
	pnlPct := 0.0
	if s.cfg.VirtualBalance > 0 {
		pnlPct = dailyPnL / s.cfg.VirtualBalance * 100
	}

	// Consecutive SL streak — cheap query against trades table.
	streak, lastSLAt, _ := s.db.CountLastNClosedLosses(ctx, s.cfg.Portfolio.ConsecutiveSLCount+5)

	return Snapshot{
		OpenPositions:       open,
		DailyRealizedPnLPct: pnlPct,
		ConsecutiveSLCount:  streak,
		LastSLClosedAt:      lastSLAt,
	}, nil
}

// openPosition computes qty + SL/TPs from the risk-pct ladder and submits
// the open via the BingX client. Persists the trade row + emits TradeOpened.
func (s *Scanner) openPosition(ctx context.Context, sym string, res MomentumResult, riskPct float64, _ Snapshot) error {
	// Get current ask for sizing & SL/TP placement.
	bt, err := s.bingx.GetBookTicker(sym)
	if err != nil {
		return fmt.Errorf("ticker: %w", err)
	}
	entryEst := bt.AskPrice
	if entryEst <= 0 {
		return fmt.Errorf("invalid ask price %v", entryEst)
	}

	// Risk amount in USDT and qty: risk_pct * virtual_balance / SL_distance.
	slDist := entryEst * s.cfg.PosMgr.SLPct / 100
	if slDist <= 0 {
		return fmt.Errorf("non-positive SL distance")
	}
	riskUSD := s.cfg.VirtualBalance * riskPct / 100
	qty := riskUSD / slDist
	if qty <= 0 {
		return fmt.Errorf("computed qty<=0")
	}

	sl := entryEst * (1 - s.cfg.PosMgr.SLPct/100)
	tp1 := entryEst * (1 + s.cfg.PosMgr.TP1Pct/100)
	tp2 := entryEst * (1 + s.cfg.PosMgr.TP2Pct/100)
	tp3 := entryEst * (1 + s.cfg.PosMgr.TP3Pct/100)

	if s.cfg.DryRun {
		logger.Info("scanner.dry_run.would_open", map[string]interface{}{
			"symbol": sym, "qty": qty, "entry_est": entryEst,
			"sl": sl, "tp1": tp1, "tp2": tp2, "tp3": tp3,
			"risk_pct": riskPct,
		})
		// Even in dry-run we record a trade row for analytics.
		_ = s.recordTrade(ctx, sym, entryEst, qty, sl, tp1, tp2, tp3, res, riskPct, "DRYRUN")
		return nil
	}

	openRes, err := s.bingx.OpenLongPosition(ctx, bingx.OpenRequest{
		Symbol:      sym,
		Quantity:    qty,
		StopLoss:    sl,
		TakeProfits: []float64{tp1, tp2, tp3},
		TPClosePcts: []int{s.cfg.PosMgr.TP1ClosePct, s.cfg.PosMgr.TP2ClosePct, s.cfg.PosMgr.TP3ClosePct},
		Leverage:    s.cfg.Leverage,
	})
	if err != nil {
		return err
	}

	// Critical: verify SL was placed on exchange. If not, the position is
	// UNPROTECTED — fall back to local position_mgr poll, but raise loud alert.
	if !openRes.SLPlaced {
		logger.Error("scanner.sl_placement_failed", map[string]interface{}{
			"symbol": sym, "sl_target": sl, "qty": openRes.FilledQty,
			"err":     fmt.Sprintf("%v", openRes.SLPlaceErr),
			"warning": "POSITION OPEN WITHOUT EXCHANGE SL — relying on local poll only",
		})
	}
	if openRes.TPsPlaced < len([]float64{tp1, tp2, tp3}) {
		logger.Info("scanner.tp_placement_partial", map[string]interface{}{
			"symbol": sym, "placed": openRes.TPsPlaced, "expected": 3,
		})
	}

	entry := openRes.EntryPrice
	if entry == 0 {
		entry = entryEst
	}
	_ = s.recordTrade(ctx, sym, entry, openRes.FilledQty, sl, tp1, tp2, tp3, res, riskPct, openRes.OrderID)

	s.posStage[sym] = 0
	s.posPeak[sym] = entry

	s.notify.TradeOpened(TradeOpenedEvent{
		Symbol:     sym,
		Entry:      entry,
		Qty:        openRes.FilledQty,
		SL:         sl,
		TP1:        tp1,
		TP2:        tp2,
		TP3:        tp3,
		RiskPct:    riskPct,
		OIDeltaPct: res.OIDeltaPct,
		VolRatio:   res.VolumeRatio,
		Mom:        res.MomentumPct,
	})
	return nil
}

// recordTrade inserts a SHARK-context trade row; returns the trade ID.
func (s *Scanner) recordTrade(ctx context.Context, sym string, entry, qty, sl, tp1, tp2, tp3 float64,
	res MomentumResult, riskPct float64, orderID string) error {
	oi := res.OIDeltaPct
	vr := res.VolumeRatio
	mp := res.MomentumPct
	rp := riskPct
	t := &db.Trade{
		Strategy:         "shark_momentum",
		Symbol:           sym,
		Side:             "BUY",
		PositionSide:     "LONG",
		EntryPrice:       entry,
		Quantity:         qty,
		OrigQuantity:     qty,
		SLPrice:          sl,
		TP1Price:         tp1,
		TP2Price:         tp2,
		TP3Price:         tp3,
		Status:           "open",
		OrderID:          orderID,
		OpenedAt:         time.Now().UTC(),
		EntryOIDeltaPct:  &oi,
		EntryVolumeRatio: &vr,
		EntryMomentumPct: &mp,
		RiskPctUsed:      &rp,
	}
	if err := s.db.InsertTrade(ctx, t); err != nil {
		return fmt.Errorf("insert trade: %w", err)
	}
	return nil
}

// managePosition runs the phased-exit cascade for one position. Updates
// the in-memory peak before deciding so trailing-stop logic sees fresh data.
func (s *Scanner) managePosition(ctx context.Context, pos OpenPosition) {
	bt, err := s.bingx.GetBookTicker(pos.Symbol)
	if err != nil {
		return
	}
	mid := (bt.AskPrice + bt.BidPrice) / 2
	if mid <= 0 {
		return
	}
	if mid > s.posPeak[pos.Symbol] {
		s.posPeak[pos.Symbol] = mid
	}
	pos.PeakPrice = s.posPeak[pos.Symbol]
	pos.TPStage = s.posStage[pos.Symbol]

	act := DecideAction(s.cfg.PosMgr, pos, mid)
	if act.Type == "NONE" {
		return
	}

	if s.cfg.DryRun {
		logger.Info("scanner.dry_run.action", map[string]interface{}{
			"symbol": pos.Symbol, "action": act,
		})
		return
	}

	switch act.Type {
	case "MOVE_SL":
		// Dedup: DecideAction is pure and re-emits MOVE_SL on every tick while
		// its conditions hold. Without state we'd hammer BingX (idempotent but
		// wasteful) AND spam Telegram BEMove notifications every poll. Track the
		// last applied SL per symbol — if the requested NewSL matches what we
		// already pushed, this is a no-op and we skip both the API call and the
		// notification. Map is cleared on FULL_CLOSE.
		if last, ok := s.posLastSL[pos.Symbol]; ok && last == act.NewSL {
			return
		}
		if err := s.bingx.MoveStopLoss(ctx, pos.Symbol, act.NewSL); err != nil {
			logger.Error("move_sl.failed", map[string]interface{}{"symbol": pos.Symbol, "error": err.Error()})
			s.notify.Errorf("move_sl_failed: %s: %v", pos.Symbol, err)
			return
		}
		s.posLastSL[pos.Symbol] = act.NewSL
		s.notify.BEMove(BEMoveEvent{Symbol: pos.Symbol, NewSL: act.NewSL, Reason: act.Reason})

	case "PARTIAL_CLOSE":
		closeQty := pos.Quantity * float64(act.ClosePct) / 100
		exitPrice, err := s.bingx.PartialClose(ctx, pos.Symbol, closeQty)
		if err != nil {
			logger.Error("partial_close.failed", map[string]interface{}{"symbol": pos.Symbol, "error": err.Error()})
			s.notify.Errorf("partial_close_failed: %s: %v", pos.Symbol, err)
			return
		}
		realized := (exitPrice - pos.EntryPrice) * closeQty
		s.posStage[pos.Symbol] = act.Stage
		// Update DB: advance tp_stage, reduce quantity, accumulate partial PnL.
		// The DB functions UpdateTradeTPStage and AddPartialPnL exist for exactly
		// this purpose but were not wired up in the original SHARK scanner.
		newRemainingQty := pos.Quantity - closeQty
		if openTrades, dbErr := s.db.GetOpenTrades(ctx); dbErr == nil {
			for _, t := range openTrades {
				if t.Symbol == pos.Symbol {
					// SL for DB: keep existing unless stage 1 where we ratchet to entry (BE).
					newSL := t.SLPrice
					if act.Stage == 1 {
						newSL = pos.EntryPrice
					}
					_ = s.db.UpdateTradeTPStage(ctx, t.ID, act.Stage, newRemainingQty, newSL)
					_ = s.db.AddPartialPnL(ctx, t.ID, realized)
					break
				}
			}
		}
		s.posAccumPnL[pos.Symbol] += realized
		// On TP1, ratchet SL to entry (BE) for the remainder of the position.
		// Record posLastSL so the subsequent MOVE_SL→entry actions returned by
		// position_mgr (which sees pos.SL still at original level until the next
		// snapshot rebuild) don't fire duplicate BEMove notifications.
		if act.Stage == 1 {
			_ = s.bingx.MoveStopLoss(ctx, pos.Symbol, pos.EntryPrice)
			s.posLastSL[pos.Symbol] = pos.EntryPrice
		}
		s.notify.TPHit(TPHitEvent{
			Symbol:      pos.Symbol,
			Stage:       act.Stage,
			Price:       exitPrice,
			ClosePct:    act.ClosePct,
			RealizedPnL: realized,
		})

	case "FULL_CLOSE":
		exitPrice, err := s.bingx.PartialClose(ctx, pos.Symbol, pos.Quantity)
		if err != nil {
			logger.Error("full_close.failed", map[string]interface{}{"symbol": pos.Symbol, "error": err.Error()})
			s.notify.Errorf("full_close_failed: %s: %v", pos.Symbol, err)
			return
		}
		realized := (exitPrice - pos.EntryPrice) * pos.Quantity
		// Total PnL = sum of all partial closes (TP1, TP2) + this final leg.
		// posAccumPnL tracks the partial close PnL accumulated earlier in the trade.
		totalRealized := s.posAccumPnL[pos.Symbol] + realized
		// Mark the trade closed in DB. Best-effort lookup by symbol+open status.
		if openTrades, err := s.db.GetOpenTrades(ctx); err == nil {
			for _, t := range openTrades {
				if t.Symbol == pos.Symbol {
					_ = s.db.MarkTradeClosed(ctx, t.ID, act.Reason, exitPrice, totalRealized, nil)
					break
				}
			}
		}
		delete(s.posStage, pos.Symbol)
		delete(s.posPeak, pos.Symbol)
		delete(s.posLastSL, pos.Symbol)
		delete(s.posAccumPnL, pos.Symbol)
		s.notify.TradeClosed(TradeClosedEvent{
			Symbol:      pos.Symbol,
			Reason:      act.Reason,
			ExitPrice:   exitPrice,
			RealizedPnL: totalRealized,
		})
	}
}

// maybeLogRiskTransition writes a row to risk_state_log AND fires the
// notifier ONLY when the state name actually changes. Risk pct alone (e.g.
// MIXED→ALL_PROFIT bumping risk) is also a transition we report.
func (s *Scanner) maybeLogRiskTransition(ctx context.Context, state string, riskPct float64, snap Snapshot) {
	prev := s.lastRiskState
	if prev == "" {
		// On startup, hydrate from DB so we don't double-log.
		latest, err := s.db.LatestRiskState(ctx)
		if err == nil {
			prev = latest.State
		}
	}
	if state == prev {
		return
	}
	reason := "auto"
	if riskPct == 0 {
		reason = "cooldown_or_stop"
	}
	_ = s.db.InsertRiskStateLog(ctx, db.RiskStateLogEntry{
		State:               state,
		RiskPct:             riskPct,
		OpenPositions:       len(snap.OpenPositions),
		DailyRealizedPnLPct: snap.DailyRealizedPnLPct,
		ConsecutiveSLCount:  snap.ConsecutiveSLCount,
		Reason:              reason,
	})
	s.notify.RiskStateChange(RiskStateChangeEvent{
		From:                prev,
		To:                  state,
		RiskPct:             riskPct,
		OpenPositions:       len(snap.OpenPositions),
		DailyRealizedPnLPct: snap.DailyRealizedPnLPct,
		ConsecutiveSL:       snap.ConsecutiveSLCount,
	})
	s.lastRiskState = state
}

// dailySummaryLoop fires sendDailySummary at 00:00 UTC each day.
func (s *Scanner) dailySummaryLoop(ctx context.Context) {
	for {
		now := time.Now().UTC()
		nextMidnight := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 5, 0, time.UTC)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(nextMidnight)):
			s.sendDailySummary(ctx)
		}
	}
}

// sendDailySummary aggregates yesterday's PnL + win-rate + open positions
// + equity and emits a notify.DailySummary event. PnL comes from BingX
// income (the source of truth), win-rate from DB closed-trade rows.
func (s *Scanner) sendDailySummary(ctx context.Context) {
	yesterday := time.Now().UTC().Add(-24 * time.Hour)
	yStart := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 0, 0, 0, 0, time.UTC)
	yEnd := yStart.Add(24 * time.Hour)

	// Sum realized PnL across the whitelist via BingX income endpoint.
	var totalPnL float64
	if !s.cfg.DryRun {
		for _, sym := range s.cfg.Whitelist {
			v, err := s.bingx.RealizedPnLNet(sym, yStart, yEnd)
			if err != nil {
				logger.Error("daily_summary.realized_pnl.failed", map[string]interface{}{
					"symbol": sym, "error": err.Error(),
				})
				continue
			}
			totalPnL += v
		}
	}

	// Win-rate from DB.
	trades, err := s.db.TradesClosedYesterday(ctx)
	if err != nil {
		logger.Error("daily_summary.trades_closed_yesterday.failed", map[string]interface{}{"error": err.Error()})
	}

	snap, _ := s.snapshot(ctx)
	equity := 0.0
	if !s.cfg.DryRun {
		equity, _ = s.bingx.AccountBalance(ctx)
	}

	evt := buildDailySummaryEvent(yesterday, trades, totalPnL, len(snap.OpenPositions), equity)
	s.notify.DailySummary(evt)

	// Persist daily summary to performance_log so the dashboard has a per-day
	// time series of realized PnL, trade count, and win-rate. Without this
	// write the table stays empty and the dashboard's daily PnL ribbon shows
	// nothing — only the live equity is visible.
	wins := 0
	losses := 0
	for _, t := range trades {
		if t.PnL > 0 {
			wins++
		} else if t.PnL < 0 {
			losses++
		}
	}
	startingBalance := equity - totalPnL
	if perr := s.db.UpsertPerformanceLog(ctx, yStart, startingBalance, equity, totalPnL, len(trades), wins, losses); perr != nil {
		logger.Error("daily_summary.performance_log.failed", map[string]interface{}{"error": perr.Error()})
	}
}

// buildDailySummaryEvent is the pure-function side of sendDailySummary —
// extracted so tests can verify the field math without touching DB/BingX.
// `date` is "yesterday"; the caller supplies it explicitly to keep this
// deterministic.
func buildDailySummaryEvent(date time.Time, trades []db.Trade, totalPnL float64, openPositions int, equity float64) DailySummaryEvent {
	wins := 0
	for _, t := range trades {
		if t.PnL > 0 {
			wins++
		}
	}
	winRate := 0.0
	if len(trades) > 0 {
		winRate = float64(wins) / float64(len(trades)) * 100
	}
	return DailySummaryEvent{
		Date:          date.Format("2006-01-02"),
		TradesCount:   len(trades),
		WinRate:       winRate,
		RealizedPnL:   totalPnL,
		OpenPositions: openPositions,
		Equity:        equity,
	}
}
