package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	_ "github.com/lib/pq"
)

var db *sql.DB
var authUser, authPass string

func main() {
	port := flag.Int("port", 8085, "dashboard port")
	flag.Parse()

	dsn := os.Getenv("POLY_DATABASE_DSN")
	authUser = os.Getenv("POLY_DASHBOARD_USER")
	authPass = os.Getenv("POLY_DASHBOARD_PASSWORD")
	if dsn == "" || authUser == "" || authPass == "" {
		log.Fatal("POLY_DATABASE_DSN, POLY_DASHBOARD_USER and POLY_DASHBOARD_PASSWORD are required")
	}

	var err error
	db, err = sql.Open("postgres", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/", handleDashboard)
	mux.HandleFunc("/api/status", handleAPIStatus)
	mux.HandleFunc("/api/trades", handleAPITrades)
	mux.HandleFunc("/api/positions", handleAPIPositions)
	mux.HandleFunc("/api/alerts", handleAPIAlerts)
	mux.HandleFunc("/api/whales", handleAPIWhales)
	mux.HandleFunc("/api/pnl", handleAPIPnL)
	mux.HandleFunc("/api/equity", handleAPIEquity)
	mux.HandleFunc("/api/whale-feed", handleAPIWhaleFeed)
	mux.HandleFunc("/api/sniper-positions", handleAPISniperPositions)
	mux.HandleFunc("/api/activity-heatmap", handleAPIHeatmap)

	log.Printf("Dashboard listening on loopback port %d", *port)
	log.Fatal(http.ListenAndServe(fmt.Sprintf("localhost:%d", *port), basicAuth(mux)))
}

func basicAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != authUser || pass != authPass {
			w.Header().Set("WWW-Authenticate", `Basic realm="Polymarket Bots Dashboard"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func handleAPIStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	// Calculate real P&L from trades and positions
	// All-time realized PnL + unrealized PnL = total P&L
	rows, _ := db.Query(`
		SELECT bs.bot_name, bs.status, bs.trades_today,
			COALESCE((SELECT SUM(pnl) FROM trades t WHERE t.bot_name=bs.bot_name AND t.pnl IS NOT NULL), 0)::numeric(12,2) as realized_pnl,
			COALESCE((SELECT SUM(unrealized_pnl) FROM positions p WHERE p.bot_name=bs.bot_name AND p.status='open'), 0)::numeric(12,2) as unrealized_pnl,
			COALESCE((SELECT COUNT(*) FROM trades t WHERE t.bot_name=bs.bot_name), 0) as trades_alltime,
			COALESCE((SELECT COUNT(*) FROM trades t WHERE t.bot_name=bs.bot_name AND t.created_at >= CURRENT_DATE), 0) as trades_today_actual,
			COALESCE((SELECT COUNT(*) FROM positions p WHERE p.bot_name=bs.bot_name AND p.status='open'), 0) as open_positions,
			COALESCE((SELECT SUM(avg_price*size) FROM positions p WHERE p.bot_name=bs.bot_name AND p.status='open'), 0)::numeric(12,2) as invested,
			COALESCE((SELECT MIN(created_at) FROM trades t WHERE t.bot_name=bs.bot_name), NOW()) as first_trade
		FROM bot_state bs WHERE bs.status != 'disabled' ORDER BY bs.bot_name`)
	if rows == nil {
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}
	defer rows.Close()
	var bots []map[string]interface{}
	for rows.Next() {
		var name, status string
		var tradesState, tradesAlltime, tradesToday, openPos int
		var realizedPnl, unrealizedPnl, invested float64
		var firstTrade time.Time
		rows.Scan(&name, &status, &tradesState, &realizedPnl, &unrealizedPnl, &tradesAlltime, &tradesToday, &openPos, &invested, &firstTrade)
		totalPnl := realizedPnl + unrealizedPnl
		daysSinceStart := time.Since(firstTrade).Hours() / 24
		if daysSinceStart < 1 {
			daysSinceStart = 1
		}
		bots = append(bots, map[string]interface{}{
			"name": name, "status": status,
			"trades": tradesToday, "trades_alltime": tradesAlltime,
			"realized_pnl": realizedPnl, "unrealized_pnl": unrealizedPnl,
			"total_pnl": totalPnl, "invested": invested,
			"open_positions": openPos,
			"first_trade":    firstTrade.Format("2006-01-02"),
			"days_running":   int(daysSinceStart),
		})
	}
	json.NewEncoder(w).Encode(bots)
}

func handleAPITrades(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rows, _ := db.Query(`SELECT bot_name, COUNT(*), COALESCE(SUM(price*size),0)::numeric(12,2), COALESCE(SUM(pnl),0)::numeric(12,2)
		FROM trades WHERE created_at >= CURRENT_DATE GROUP BY bot_name ORDER BY bot_name`)
	if rows == nil {
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}
	defer rows.Close()
	var out []map[string]interface{}
	for rows.Next() {
		var n string
		var c int
		var v, p float64
		rows.Scan(&n, &c, &v, &p)
		out = append(out, map[string]interface{}{"bot": n, "trades": c, "volume": v, "pnl": p})
	}
	json.NewEncoder(w).Encode(out)
}

func handleAPIPositions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rows, _ := db.Query(`SELECT bot_name, market_id, side, size, avg_price, opened_at
		FROM positions WHERE status='open' ORDER BY opened_at DESC LIMIT 50`)
	if rows == nil {
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}
	defer rows.Close()
	var out []map[string]interface{}
	for rows.Next() {
		var b, m, s string
		var sz, p float64
		var o time.Time
		rows.Scan(&b, &m, &s, &sz, &p, &o)
		mid := m
		if len(mid) > 24 {
			mid = mid[:24] + "..."
		}
		out = append(out, map[string]interface{}{"bot": b, "market": mid, "side": s, "size": sz, "price": p, "opened": o.Format("15:04")})
	}
	json.NewEncoder(w).Encode(out)
}

func handleAPIAlerts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rows, _ := db.Query(`SELECT alert_type, COALESCE(bot_name,''), severity, message, created_at
		FROM alerts ORDER BY created_at DESC LIMIT 30`)
	if rows == nil {
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}
	defer rows.Close()
	var out []map[string]interface{}
	for rows.Next() {
		var t, b, s, m string
		var c time.Time
		rows.Scan(&t, &b, &s, &m, &c)
		out = append(out, map[string]interface{}{"type": t, "bot": b, "severity": s, "message": m, "time": c.Format("15:04:05")})
	}
	json.NewEncoder(w).Encode(out)
}

func handleAPIWhales(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rows, _ := db.Query(`
		SELECT w.address, w.label, w.copy_multiplier, w.total_copied_trades,
			COALESCE(s.copied, 0) as our_trades,
			COALESCE(s.total_pnl, 0) as our_pnl,
			COALESCE(s.wins, 0) as wins,
			COALESCE(s.losses, 0) as losses
		FROM whale_wallets w
		LEFT JOIN (
			SELECT whale_address,
				COUNT(*) as copied,
				COALESCE(SUM(CASE WHEN pnl > 0 THEN 1 ELSE 0 END), 0) as wins,
				COALESCE(SUM(CASE WHEN pnl < 0 THEN 1 ELSE 0 END), 0) as losses,
				COALESCE(SUM(pnl), 0) as total_pnl
			FROM trades WHERE bot_name='copy' AND whale_address IS NOT NULL
			GROUP BY whale_address
		) s ON w.address = s.whale_address
		WHERE w.active=true
		ORDER BY w.total_copied_trades DESC`)
	if rows == nil {
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}
	defer rows.Close()
	var out []map[string]interface{}
	for rows.Next() {
		var a, l string
		var dm, ourPnl float64
		var tc, ourTrades, wins, losses int
		rows.Scan(&a, &l, &dm, &tc, &ourTrades, &ourPnl, &wins, &losses)
		wr := 0.0
		if wins+losses > 0 {
			wr = float64(wins) / float64(wins+losses) * 100
		}
		out = append(out, map[string]interface{}{
			"address": a[:10] + "...", "label": l, "multiplier": dm,
			"trades": tc, "our_trades": ourTrades,
			"win_rate": wr, "pnl": ourPnl,
		})
	}
	json.NewEncoder(w).Encode(out)
}

func handleAPIPnL(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rows, _ := db.Query(`SELECT bot_name, DATE_TRUNC('hour', created_at) as h, COALESCE(SUM(pnl),0)::numeric(10,2), COUNT(*)
		FROM trades WHERE created_at >= CURRENT_DATE AND pnl IS NOT NULL
		GROUP BY bot_name, h ORDER BY h`)
	if rows == nil {
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}
	defer rows.Close()
	var out []map[string]interface{}
	for rows.Next() {
		var b string
		var h time.Time
		var p float64
		var c int
		rows.Scan(&b, &h, &p, &c)
		out = append(out, map[string]interface{}{"bot": b, "hour": h.Format("15:00"), "pnl": p, "trades": c})
	}
	json.NewEncoder(w).Encode(out)
}

func handleAPIEquity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rows, _ := db.Query(`
		WITH cumulative AS (
			SELECT bot_name, created_at,
				SUM(CASE WHEN side='BUY' THEN -price*size ELSE COALESCE(pnl,0) END) 
				OVER (PARTITION BY bot_name ORDER BY created_at) as equity_change
			FROM trades WHERE created_at >= CURRENT_DATE
		)
		SELECT bot_name, 
			DATE_TRUNC('minute', created_at) as t,
			1000 + AVG(equity_change) as equity
		FROM cumulative
		GROUP BY bot_name, DATE_TRUNC('minute', created_at)
		ORDER BY t`)
	if rows == nil {
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}
	defer rows.Close()
	var out []map[string]interface{}
	for rows.Next() {
		var b string
		var t time.Time
		var e float64
		rows.Scan(&b, &t, &e)
		out = append(out, map[string]interface{}{"bot": b, "time": t.Format("15:04"), "equity": e})
	}
	json.NewEncoder(w).Encode(out)
}

func handleAPIWhaleFeed(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rows, _ := db.Query(`
		SELECT t.market_id, t.side, t.price, t.size, t.created_at, t.dry_run
		FROM trades t WHERE t.bot_name = 'copy' 
		ORDER BY t.created_at DESC LIMIT 30`)
	if rows == nil {
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}
	defer rows.Close()
	var out []map[string]interface{}
	for rows.Next() {
		var m, s string
		var p, sz float64
		var c time.Time
		var dr bool
		rows.Scan(&m, &s, &p, &sz, &c, &dr)
		mid := m
		if len(mid) > 20 {
			mid = mid[:20] + "..."
		}
		out = append(out, map[string]interface{}{"market": mid, "side": s, "price": p, "size": sz, "time": c.Format("15:04:05"), "sim": dr})
	}
	json.NewEncoder(w).Encode(out)
}

func handleAPISniperPositions(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rows, _ := db.Query(`
		SELECT p.market_id, p.size, p.avg_price, p.opened_at,
			m.question, m.slug
		FROM positions p
		LEFT JOIN markets m ON p.market_id = m.condition_id
		WHERE p.bot_name='sniper' AND p.status='open'
		ORDER BY p.opened_at DESC LIMIT 50`)
	if rows == nil {
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}
	defer rows.Close()
	var out []map[string]interface{}
	for rows.Next() {
		var mid string
		var sz, price float64
		var opened time.Time
		var question, slug sql.NullString
		rows.Scan(&mid, &sz, &price, &opened, &question, &slug)
		q := mid[:min(len(mid), 30)]
		if question.Valid {
			q = question.String
		}
		if len(q) > 60 {
			q = q[:60] + "..."
		}
		out = append(out, map[string]interface{}{
			"market": q, "size": sz, "entry_price": price,
			"cost": price * sz, "potential": sz * 1.0,
			"multiplier": 1.0 / price, "opened": opened.Format("15:04"),
		})
	}
	json.NewEncoder(w).Encode(out)
}

func handleAPIHeatmap(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	rows, _ := db.Query(`
		SELECT bot_name, EXTRACT(hour FROM created_at)::int as hour, COUNT(*) as trades
		FROM trades WHERE created_at >= CURRENT_DATE - INTERVAL '7 days'
		GROUP BY bot_name, hour ORDER BY bot_name, hour`)
	if rows == nil {
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}
	defer rows.Close()
	var out []map[string]interface{}
	for rows.Next() {
		var b string
		var h, c int
		rows.Scan(&b, &h, &c)
		out = append(out, map[string]interface{}{"bot": b, "hour": h, "trades": c})
	}
	json.NewEncoder(w).Encode(out)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func handleDashboard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, dashboardHTML)
}

const dashboardHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<meta name="apple-mobile-web-app-capable" content="yes">
<meta name="apple-mobile-web-app-title" content="PolyBots">
<title>🚀 Polymarket Bots</title>
<style>
*{margin:0;padding:0;box-sizing:border-box}
body{font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',sans-serif;background:#0a0a0f;color:#e0e0e0;padding:12px;max-width:1400px;margin:0 auto}
h1{color:#00d4ff;margin-bottom:16px;font-size:1.4em}
h2{color:#8b8bff;margin:20px 0 8px;font-size:1em;text-transform:uppercase;letter-spacing:1px}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(250px,1fr));gap:12px}
.card{background:#1a1a2e;border-radius:10px;padding:14px;border:1px solid #2a2a4e;transition:border-color .3s}
.card:hover{border-color:#4a4a8e}
.card.green{border-left:3px solid #00ff88}
.card.red{border-left:3px solid #ff4444}
.card.blue{border-left:3px solid #4488ff}
.card.purple{border-left:3px solid #aa66ff}
.stat{font-size:1.8em;font-weight:700;margin:4px 0}
.stat.pos{color:#00ff88}.stat.neg{color:#ff4444}.stat.neutral{color:#8b8bff}
.label{color:#666;font-size:.75em;text-transform:uppercase;letter-spacing:.5px}
.sub{color:#888;font-size:.85em;margin-top:4px}
table{width:100%;border-collapse:collapse;margin-top:8px;font-size:.85em}
th,td{padding:6px 8px;text-align:left;border-bottom:1px solid #1a1a2e}
th{color:#666;font-weight:500;text-transform:uppercase;font-size:.75em;letter-spacing:.5px}
tr:hover{background:#1a1a2e}
.badge{display:inline-block;padding:2px 6px;border-radius:4px;font-size:.75em;font-weight:600}
.badge.running{background:#00ff8822;color:#00ff88}
.badge.stopped{background:#ff444422;color:#ff4444}
.badge.critical{background:#ff444422;color:#ff4444}
.badge.warning{background:#ffaa0022;color:#ffaa00}
.badge.info{background:#4488ff22;color:#4488ff}
.badge.BUY{background:#00ff8822;color:#00ff88}
.badge.SELL{background:#ff444422;color:#ff4444}
.tabs{display:flex;gap:4px;margin:16px 0 8px;flex-wrap:wrap}
.tab{padding:6px 14px;border-radius:6px;cursor:pointer;background:#1a1a2e;color:#888;border:1px solid #2a2a4e;font-size:.85em}
.tab.active{background:#2a2a4e;color:#00d4ff;border-color:#4488ff}
.section{display:none}.section.active{display:block}
.chart-container{background:#1a1a2e;border-radius:10px;padding:14px;border:1px solid #2a2a4e;margin-top:8px;min-height:200px}
canvas{width:100%!important;max-height:250px}
.feed-item{padding:8px;border-bottom:1px solid #1a1a2e;display:flex;justify-content:space-between;align-items:center}
.feed-item:hover{background:#1a1a2e}
.feed-time{color:#666;font-size:.75em;min-width:60px}
.feed-text{flex:1;margin:0 8px;font-size:.85em}
.sniper-card{background:#1a1a2e;border-radius:8px;padding:10px;margin:4px 0;display:flex;justify-content:space-between;align-items:center;border:1px solid #2a2a4e}
.sniper-card .potential{color:#00ff88;font-weight:700}
.heatmap{display:grid;grid-template-columns:repeat(24,1fr);gap:2px;margin-top:8px}
.heat-cell{aspect-ratio:1;border-radius:3px;display:flex;align-items:center;justify-content:center;font-size:.6em;color:#fff}
.refresh-bar{display:flex;justify-content:space-between;align-items:center;margin-top:16px;padding:8px;color:#444;font-size:.75em}
@media(max-width:600px){.grid{grid-template-columns:1fr}.tabs{overflow-x:auto}h1{font-size:1.1em}}
</style>
</head>
<body>
<h1>🚀 Polymarket Bots <span style="color:#444;font-size:.6em">LIVE</span></h1>

<div class="grid" id="bot-cards"></div>

<div class="tabs">
  <div class="tab active" onclick="showTab('overview')">📊 Overview</div>
  <div class="tab" onclick="showTab('sniper')">🎯 Sniper</div>
  <div class="tab" onclick="showTab('whales')">🐋 Whales</div>
  <div class="tab" onclick="showTab('alerts')">🔔 Alerts</div>
  <div class="tab" onclick="showTab('equity')">📈 Equity</div>
  <div class="tab" onclick="showTab('heatmap')">🗓 Activity</div>
</div>

<div id="overview" class="section active">
  <h2>📈 Trades Today</h2>
  <table><thead><tr><th>Bot</th><th>Trades</th><th>Volume</th><th>P&L</th></tr></thead><tbody id="trades-body"></tbody></table>
  
  <h2>📊 Open Positions</h2>
  <table><thead><tr><th>Bot</th><th>Market</th><th>Side</th><th>Size</th><th>Price</th><th>Time</th></tr></thead><tbody id="positions-body"></tbody></table>
</div>

<div id="sniper" class="section">
  <h2>🎯 Sniper Positions — Lottery Tickets</h2>
  <div id="sniper-stats" class="grid" style="margin-bottom:12px"></div>
  <div id="sniper-list"></div>
</div>

<div id="whales" class="section">
  <h2>🐋 Whale Tracking</h2>
  <table><thead><tr><th>Whale</th><th>Their Trades</th><th>Our Copies</th><th>Win Rate</th><th>Our P&L</th></tr></thead><tbody id="whales-body"></tbody></table>
  
  <h2>🐋 Recent Whale Copies</h2>
  <div id="whale-feed"></div>
</div>

<div id="alerts" class="section">
  <h2>🔔 Alerts & Events</h2>
  <table><thead><tr><th>Time</th><th>Type</th><th>Bot</th><th>Message</th></tr></thead><tbody id="alerts-body"></tbody></table>
</div>

<div id="equity" class="section">
  <h2>📈 Equity Curve (Today)</h2>
  <div class="chart-container"><canvas id="equity-chart"></canvas></div>
  
  <h2>💰 Hourly P&L</h2>
  <div class="chart-container"><canvas id="pnl-chart"></canvas></div>
</div>

<div id="heatmap" class="section">
  <h2>🗓 Trading Activity by Hour (7 days)</h2>
  <div id="heatmap-container"></div>
</div>

<div class="refresh-bar">
  <span>Auto-refresh: 15s</span>
  <span id="last-update"></span>
</div>

<script src="https://cdn.jsdelivr.net/npm/chart.js@4/dist/chart.umd.min.js"></script>
<script>
let equityChart, pnlChart;
const colors = {sniper:'#ff6b6b',maker:'#4ecdc4',copy:'#ffe66d'};

function showTab(id) {
  document.querySelectorAll('.section').forEach(s => s.classList.remove('active'));
  document.querySelectorAll('.tab').forEach(t => t.classList.remove('active'));
  document.getElementById(id).classList.add('active');
  event.target.classList.add('active');
}

async function f(url) { try { return await (await fetch(url)).json() || []; } catch { return []; } }

async function refresh() {
  // Bot cards
  const bots = await f('/api/status');
  const cards = document.getElementById('bot-cards');
  const icons = {sniper:'🎯',maker:'📊',copy:'🐋'};
  cards.innerHTML = (bots||[]).map(b => {
    const cls = b.status==='running'?'green':'red';
    const pCls = (b.total_pnl||0)>=0?'pos':'neg';
    const sign = (b.total_pnl||0)>=0?'+':'';
    const equity = (b.invested||0) + (b.unrealized_pnl||0);
    const rPnl = b.realized_pnl||0;
    const uPnl = b.unrealized_pnl||0;
    return '<div class="card '+cls+'"><div class="label">'+(icons[b.name]||'🤖')+' '+b.name+
      ' <span style="color:#444;font-size:.8em">('+(b.days_running||0)+'d)</span></div>'+
      '<div class="stat '+pCls+'">'+sign+'$'+(b.total_pnl||0).toFixed(2)+'</div>'+
      '<div class="sub" style="color:#888;font-size:.75em">All-time P&L (realized: $'+rPnl.toFixed(2)+' + unrealized: $'+uPnl.toFixed(2)+')</div>'+
      '<div class="sub"><span class="badge '+b.status+'">'+b.status+'</span> '+
      b.trades+' today / '+(b.trades_alltime||0)+' total trades</div>'+
      '<div class="sub" style="margin-top:4px;font-size:.75em;color:#666">💰 Invested: $'+(b.invested||0).toFixed(0)+
      ' | Positions: '+(b.open_positions||0)+'</div></div>';
  }).join('');

  // Trades
  const trades = await f('/api/trades');
  document.getElementById('trades-body').innerHTML = (trades||[]).map(t => {
    const pCls = t.pnl>=0?'pos':'neg';
    return '<tr><td>'+t.bot+'</td><td>'+t.trades+'</td><td>$'+t.volume+'</td><td class="stat '+pCls+'" style="font-size:.9em">$'+t.pnl+'</td></tr>';
  }).join('');

  // Positions
  const pos = await f('/api/positions');
  document.getElementById('positions-body').innerHTML = (pos||[]).slice(0,20).map(p =>
    '<tr><td>'+p.bot+'</td><td style="font-size:.8em">'+p.market+'</td><td><span class="badge '+p.side+'">'+p.side+'</span></td><td>'+p.size.toFixed(0)+'</td><td>$'+p.price.toFixed(4)+'</td><td>'+p.opened+'</td></tr>'
  ).join('');

  // Sniper
  const sniperPos = await f('/api/sniper-positions');
  const totalCost = (sniperPos||[]).reduce((s,p) => s+p.cost, 0);
  const totalPotential = (sniperPos||[]).reduce((s,p) => s+p.potential, 0);
  const avgMult = totalCost>0 ? totalPotential/totalCost : 0;
  document.getElementById('sniper-stats').innerHTML = 
    '<div class="card blue"><div class="label">Positions</div><div class="stat neutral">'+(sniperPos||[]).length+'</div></div>'+
    '<div class="card blue"><div class="label">Total Cost</div><div class="stat neg">$'+totalCost.toFixed(2)+'</div></div>'+
    '<div class="card blue"><div class="label">Max Potential</div><div class="stat pos">$'+totalPotential.toFixed(0)+'</div></div>'+
    '<div class="card blue"><div class="label">Avg Multiplier</div><div class="stat neutral">'+avgMult.toFixed(0)+'x</div></div>';
  document.getElementById('sniper-list').innerHTML = (sniperPos||[]).map(p => 
    '<div class="sniper-card"><div style="flex:1"><div style="font-size:.85em">'+p.market+'</div>'+
    '<div style="font-size:.75em;color:#666">'+p.size.toFixed(0)+' shares @ $'+p.entry_price.toFixed(4)+' = $'+p.cost.toFixed(2)+'</div></div>'+
    '<div class="potential">'+p.multiplier.toFixed(0)+'x</div></div>'
  ).join('');

  // Whales
  const whales = await f('/api/whales');
  document.getElementById('whales-body').innerHTML = (whales||[]).map(w => {
    const pCls = (w.pnl||0)>=0?'pos':'neg';
    const sign = (w.pnl||0)>=0?'+':'';
    return '<tr><td>'+w.label+'</td><td>'+w.trades.toLocaleString()+'</td><td>'+(w.our_trades||0).toLocaleString()+'</td><td>'+(w.win_rate||0).toFixed(0)+'%</td><td class="stat '+pCls+'" style="font-size:.9em">'+sign+'$'+(w.pnl||0).toFixed(2)+'</td></tr>';
  }).join('');

  const feed = await f('/api/whale-feed');
  document.getElementById('whale-feed').innerHTML = (feed||[]).map(f =>
    '<div class="feed-item"><span class="feed-time">'+f.time+'</span>'+
    '<span class="feed-text"><span class="badge '+f.side+'">'+f.side+'</span> '+f.market+'</span>'+
    '<span style="color:'+(f.side==="BUY"?"#00ff88":"#ff4444")+'">'+f.size.toFixed(0)+' @ $'+f.price.toFixed(4)+'</span></div>'
  ).join('');

  // Alerts
  const alerts = await f('/api/alerts');
  document.getElementById('alerts-body').innerHTML = (alerts||[]).map(a =>
    '<tr><td>'+a.time+'</td><td><span class="badge '+a.severity+'">'+a.type+'</span></td><td>'+a.bot+'</td><td style="font-size:.85em">'+a.message+'</td></tr>'
  ).join('');

  // Equity chart
  const equity = await f('/api/equity');
  updateEquityChart(equity||[]);

  // PnL chart
  const pnl = await f('/api/pnl');
  updatePnLChart(pnl||[]);

  // Heatmap
  const heatmap = await f('/api/activity-heatmap');
  updateHeatmap(heatmap||[]);

  document.getElementById('last-update').textContent = 'Updated: '+new Date().toLocaleTimeString();
}

function updateEquityChart(data) {
  const ctx = document.getElementById('equity-chart');
  if (!ctx) return;
  const grouped = {};
  data.forEach(d => { if(!grouped[d.bot]) grouped[d.bot]=[]; grouped[d.bot].push({x:d.time,y:d.equity}); });
  const datasets = Object.entries(grouped).map(([bot,pts]) => ({
    label:bot, data:pts.map(p=>p.y), borderColor:colors[bot]||'#fff', backgroundColor:'transparent',
    tension:.3, pointRadius:0, borderWidth:2
  }));
  const labels = Object.values(grouped)[0]?.map(p=>p.x) || [];
  if(equityChart) equityChart.destroy();
  equityChart = new Chart(ctx, {type:'line',data:{labels,datasets},options:{
    responsive:true,plugins:{legend:{labels:{color:'#888'}}},
    scales:{x:{ticks:{color:'#444',maxTicksLimit:12}},y:{ticks:{color:'#444',callback:v=>'$'+v}}}}});
}

function updatePnLChart(data) {
  const ctx = document.getElementById('pnl-chart');
  if (!ctx) return;
  const grouped = {};
  data.forEach(d => { if(!grouped[d.bot]) grouped[d.bot]=[]; grouped[d.bot].push({x:d.hour,y:d.pnl}); });
  const datasets = Object.entries(grouped).map(([bot,pts]) => ({
    label:bot, data:pts.map(p=>p.y), backgroundColor:colors[bot]||'#fff', borderRadius:4
  }));
  const labels = [...new Set(data.map(d=>d.hour))];
  if(pnlChart) pnlChart.destroy();
  pnlChart = new Chart(ctx, {type:'bar',data:{labels,datasets},options:{
    responsive:true,plugins:{legend:{labels:{color:'#888'}}},
    scales:{x:{ticks:{color:'#444'}},y:{ticks:{color:'#444',callback:v=>'$'+v}}}}});
}

function updateHeatmap(data) {
  const container = document.getElementById('heatmap-container');
  const bots = [...new Set(data.map(d=>d.bot))];
  let html = '';
  bots.forEach(bot => {
    html += '<div style="margin:8px 0"><div class="label" style="margin-bottom:4px">'+(bot)+'</div><div class="heatmap">';
    const botData = {};
    data.filter(d=>d.bot===bot).forEach(d => botData[d.hour]=d.trades);
    for(let h=0;h<24;h++) {
      const t = botData[h]||0;
      const intensity = Math.min(t/20, 1);
      const bg = 'rgba('+(bot==='sniper'?'255,107,107':bot==='maker'?'78,205,196':'255,230,109')+','+intensity+')';
      html += '<div class="heat-cell" style="background:'+bg+'" title="'+h+':00 — '+t+' trades">'+h+'</div>';
    }
    html += '</div></div>';
  });
  container.innerHTML = html;
}

refresh();
setInterval(refresh, 15000);
</script>
</body>
</html>`
