#!/usr/bin/env node


const CFG = {
  startingBalance: Number(process.env.SIMULATED_BALANCE || 10000),
  riskPct: 3.0,
  feeRate: 0.0005,
  slipTicks: 1,
  tickSize: 0.1,

  leverage: 20,
  maxNotionalSafetyPct: 50, // use at most 50% of allowed notional → headroom for slippage/funding
  minAtrAbs: 2.0,
  minSlDistAbs: 3.5,

  htfEmaPeriod: 50,
  htfSlopeLookbackHours: 4,
  htfSlopeThresholdPct: 0.0,

  m5EmaFast: 20,
  m5EmaSlow: 50,
  rsiPeriod: 14,
  rsiMin: 30,
  rsiMax: 70,
  atrPeriod: 14,

  swingLookback: 5,
  minSlAtrMult: 1.0,
  maxSlAtrMult: 2.0,

  tp1RR: 3.0, // single TP at 3R, full close
  tp1Pct: 1.0, // close 100% at TP1
  tp2RR: 99.0, // disabled
  tp2Pct: 0.0,
  trailAtrMult: 0.0, // disabled

  volFilter: false,
  volMultiplier: 1.2,

  maxTradesDay: 10,
  dailyLossCapPct: 4.0,
};

function ema(values, period) {
  const k = 2 / (period + 1);
  const out = new Array(values.length).fill(null);
  let prev = null;
  let sum = 0;
  for (let i = 0; i < values.length; i++) {
    if (i < period - 1) {
      sum += values[i];
      continue;
    }
    if (i === period - 1) {
      sum += values[i];
      prev = sum / period;
      out[i] = prev;
      continue;
    }
    prev = values[i] * k + prev * (1 - k);
    out[i] = prev;
  }
  return out;
}

function rsi(closes, period) {
  const out = new Array(closes.length).fill(null);
  if (closes.length < period + 1) return out;
  let g = 0;
  let l = 0;
  for (let i = 1; i <= period; i++) {
    const d = closes[i] - closes[i - 1];
    if (d >= 0) g += d;
    else l += -d;
  }
  let avgG = g / period;
  let avgL = l / period;
  out[period] = 100 - 100 / (1 + (avgL === 0 ? 100 : avgG / avgL));
  for (let i = period + 1; i < closes.length; i++) {
    const d = closes[i] - closes[i - 1];
    const gi = d > 0 ? d : 0;
    const li = d < 0 ? -d : 0;
    avgG = (avgG * (period - 1) + gi) / period;
    avgL = (avgL * (period - 1) + li) / period;
    out[i] = 100 - 100 / (1 + (avgL === 0 ? 100 : avgG / avgL));
  }
  return out;
}

function atr(candles, period) {
  const trs = candles.map((c, i) => {
    if (i === 0) return c.high - c.low;
    const p = candles[i - 1].close;
    return Math.max(c.high - c.low, Math.abs(c.high - p), Math.abs(c.low - p));
  });
  const out = new Array(candles.length).fill(null);
  let sum = 0;
  for (let i = 0; i < period; i++) sum += trs[i];
  out[period - 1] = sum / period;
  for (let i = period; i < trs.length; i++) out[i] = (out[i - 1] * (period - 1) + trs[i]) / period;
  return out;
}

function swingLow(candles, idx, lookback) {
  let lo = Infinity;
  for (let i = Math.max(0, idx - lookback + 1); i <= idx; i++) if (candles[i].low < lo) lo = candles[i].low;
  return lo;
}
function swingHigh(candles, idx, lookback) {
  let hi = -Infinity;
  for (let i = Math.max(0, idx - lookback + 1); i <= idx; i++) if (candles[i].high > hi) hi = candles[i].high;
  return hi;
}

function aggregateToH1(m5) {

  const byHour = new Map();
  for (const c of m5) {
    const hour = Math.floor(c.time / 3600000) * 3600000;
    if (!byHour.has(hour)) {
      byHour.set(hour, { time: hour, open: c.open, high: c.high, low: c.low, close: c.close, volume: c.volume });
    } else {
      const h = byHour.get(hour);
      h.high = Math.max(h.high, c.high);
      h.low = Math.min(h.low, c.low);
      h.close = c.close;
      h.volume += c.volume || 0;
    }
  }
  return Array.from(byHour.values()).sort((a, b) => a.time - b.time);
}

function run(m5, h1) {
  const closes = m5.map((c) => c.close);
  const vols = m5.map((c) => c.volume || 1);
  const emaFast = ema(closes, CFG.m5EmaFast);
  const emaSlow = ema(closes, CFG.m5EmaSlow);
  const rsiArr = rsi(closes, CFG.rsiPeriod);
  const atrArr = atr(m5, CFG.atrPeriod);

  const volMa = new Array(closes.length).fill(null);
  for (let i = 19; i < vols.length; i++) {
    let s = 0;
    for (let j = i - 19; j <= i; j++) s += vols[j];
    volMa[i] = s / 20;
  }

  const h1Closes = h1.map((c) => c.close);
  const h1EmaArr = ema(h1Closes, CFG.htfEmaPeriod);
  function htfDirAt(timeMs) {

    let latestIdx = -1;
    for (let i = 0; i < h1.length; i++) {
      if (h1[i].time > timeMs) break;
      latestIdx = i;
    }
    if (latestIdx < CFG.htfEmaPeriod + CFG.htfSlopeLookbackHours) return { dir: 'FLAT', slope: null };
    const nowE = h1EmaArr[latestIdx];
    const thenE = h1EmaArr[latestIdx - CFG.htfSlopeLookbackHours];
    if (nowE === null || thenE === null) return { dir: 'FLAT', slope: null };
    const slopePct = ((nowE - thenE) / thenE) * 100;
    let dir = 'FLAT';
    if (slopePct > CFG.htfSlopeThresholdPct) dir = 'LONG';
    else if (slopePct < -CFG.htfSlopeThresholdPct) dir = 'SHORT';
    return { dir, slope: slopePct };
  }

  let balance = CFG.startingBalance;
  let peakBal = balance;
  let maxDD = 0;
  const trades = [];
  const equityCurve = [];
  const signalLog = [];
  const reject = { no_ind: 0, flat_htf: 0, no_touch: 0, no_side: 0, rsi_range: 0, vol: 0, sl_too_wide: 0, sl_too_tight: 0, dead_atr: 0, qty_zero: 0, notional_capped: 0, entered: 0 };

  let pos = null;
  let currentDay = null;
  let dayStartBal = balance;
  let dayTrades = 0;
  let dayLocked = false;

  const daySummary = {};

  const closeExit = (price, qty, reason, time) => {
    const sm = pos.side === 'LONG' ? 1 : -1;
    const gross = (price - pos.entry) * sm * qty;
    const exitFee = price * qty * CFG.feeRate;
    const entryFeePortion = (pos.entryFee * qty) / pos.origQty;
    const net = gross - exitFee - entryFeePortion;
    balance += net;
    trades.push({
      side: pos.side,
      entry: +pos.entry.toFixed(4),
      exit: +price.toFixed(4),
      qty: +qty.toFixed(4),
      gross: +gross.toFixed(4),
      fee: +(-(exitFee + entryFeePortion)).toFixed(4),
      net: +net.toFixed(4),
      reason,
      openedAt: new Date(pos.openTime).toISOString(),
      closedAt: new Date(time).toISOString(),
      durMin: Math.round((time - pos.openTime) / 60000),
      sl_init: +pos.slInitial.toFixed(4),
      tp1: +pos.tp1.toFixed(4),
      tp2: +pos.tp2.toFixed(4),
    });
    pos.remaining -= qty;
  };

  const startIdx = Math.max(CFG.m5EmaSlow, CFG.rsiPeriod + 1, CFG.atrPeriod, 21);

  for (let i = startIdx; i < m5.length; i++) {
    const c = m5[i];
    const day = new Date(c.time).toISOString().slice(0, 10);

    if (currentDay !== day) {
      if (currentDay !== null) daySummary[currentDay].endBal = balance;
      currentDay = day;
      dayStartBal = balance;
      dayTrades = 0;
      dayLocked = false;
      daySummary[day] = { startBal: balance, endBal: balance, trades: 0 };
    }

    const dayPnlPct = ((balance - dayStartBal) / dayStartBal) * 100;
    if (dayPnlPct <= -CFG.dailyLossCapPct) dayLocked = true;

    if (pos) {
      const barLo = c.low;
      const barHi = c.high;
      if (pos.side === 'LONG') {
        pos.peakPrice = Math.max(pos.peakPrice, barHi);
      } else {
        pos.peakPrice = Math.min(pos.peakPrice, barLo);
      }

      let hitSL = false;
      if (pos.side === 'LONG' && barLo <= pos.slCurrent) hitSL = true;
      if (pos.side === 'SHORT' && barHi >= pos.slCurrent) hitSL = true;

      if (hitSL) {
        const exitPx =
          pos.side === 'LONG'
            ? pos.slCurrent - CFG.slipTicks * CFG.tickSize
            : pos.slCurrent + CFG.slipTicks * CFG.tickSize;
        const reason = pos.tp1Hit ? (pos.tp2Hit ? 'trailing' : 'breakeven') : 'SL';
        closeExit(exitPx, pos.remaining, reason, c.time);
        pos = null;
      } else {

        if (!pos.tp1Hit) {
          const hit =
            pos.side === 'LONG' ? barHi >= pos.tp1 : barLo <= pos.tp1;
          if (hit) {
            const closeQty = +(pos.origQty * CFG.tp1Pct).toFixed(4);
            closeExit(pos.tp1, closeQty, 'TP1', c.time);
            pos.tp1Hit = true;

            const feeBuf = (pos.entry * CFG.feeRate * 2) / Math.max(pos.remaining, 0.001);
            pos.slCurrent =
              pos.side === 'LONG' ? pos.entry + feeBuf : pos.entry - feeBuf;
          }
        }

        if (pos && pos.tp1Hit && !pos.tp2Hit) {
          const hit =
            pos.side === 'LONG' ? barHi >= pos.tp2 : barLo <= pos.tp2;
          if (hit) {
            const closeQty = +(pos.origQty * CFG.tp2Pct).toFixed(4);
            closeExit(pos.tp2, Math.min(closeQty, pos.remaining), 'TP2', c.time);
            pos.tp2Hit = true;
          }
        }

        if (pos && pos.tp2Hit) {
          const a = atrArr[i] || 0;
          if (pos.side === 'LONG') {
            const trail = pos.peakPrice - a * CFG.trailAtrMult;
            if (trail > pos.slCurrent) pos.slCurrent = trail;
          } else {
            const trail = pos.peakPrice + a * CFG.trailAtrMult;
            if (trail < pos.slCurrent) pos.slCurrent = trail;
          }
        }
        if (pos && pos.remaining < 0.001) pos = null;
      }
    }

    if (!pos && !dayLocked && dayTrades < CFG.maxTradesDay) {
      const ef = emaFast[i];
      const r = rsiArr[i];
      const a = atrArr[i];
      const vm = volMa[i];
      if (ef === null || r === null || a === null || vm === null) { reject.no_ind++; continue; }

      const htf = htfDirAt(c.time);
      if (htf.dir === 'FLAT') { reject.flat_htf++; continue; }

      const prev = m5[i - 1];
      const prevEf = emaFast[i - 1];
      if (prevEf === null) { reject.no_ind++; continue; }

      const touchedEma = htf.dir === 'LONG' ? prev.low <= prevEf : prev.high >= prevEf;
      if (!touchedEma) { reject.no_touch++; continue; }

      const aboveEma = c.close > ef;
      const belowEma = c.close < ef;




      let side = null;
      if (htf.dir === 'LONG' && aboveEma) side = 'LONG';
      if (htf.dir === 'SHORT' && belowEma) side = 'SHORT';
      if (!side) { reject.no_side++; continue; }

      if (r < CFG.rsiMin || r > CFG.rsiMax) { reject.rsi_range++; continue; }
      if (CFG.volFilter && c.volume < vm * CFG.volMultiplier) { reject.vol++; continue; }

      if (a < CFG.minAtrAbs) { reject.dead_atr++; continue; }

      let slPx;
      if (side === 'LONG') {
        slPx = swingLow(m5, i, CFG.swingLookback) - 0.1 * a;
      } else {
        slPx = swingHigh(m5, i, CFG.swingLookback) + 0.1 * a;
      }
      const slDistStruct = Math.abs(c.close - slPx);
      const slDistMin = Math.max(a * CFG.minSlAtrMult, CFG.minSlDistAbs);
      const slDist = Math.max(slDistStruct, slDistMin);
      if (slDist > a * CFG.maxSlAtrMult) { reject.sl_too_wide++; continue; }
      if (slDist < CFG.minSlDistAbs) { reject.sl_too_tight++; continue; }

      const riskAmt = balance * (CFG.riskPct / 100);
      let qty = riskAmt / slDist;


      const maxNotional = balance * CFG.leverage * (CFG.maxNotionalSafetyPct / 100);
      const maxQty = maxNotional / c.close;
      let cappedByNotional = false;
      if (qty > maxQty) {
        qty = maxQty;
        cappedByNotional = true;
      }
      qty = Math.floor(qty * 1000) / 1000;
      if (qty < 0.001) { reject.qty_zero++; continue; }
      if (cappedByNotional) reject.notional_capped++;

      const entryPx =
        side === 'LONG'
          ? c.close + CFG.slipTicks * CFG.tickSize
          : c.close - CFG.slipTicks * CFG.tickSize;

      const slPrice = side === 'LONG' ? entryPx - slDist : entryPx + slDist;
      const tp1 = side === 'LONG' ? entryPx + slDist * CFG.tp1RR : entryPx - slDist * CFG.tp1RR;
      const tp2 = side === 'LONG' ? entryPx + slDist * CFG.tp2RR : entryPx - slDist * CFG.tp2RR;

      const entryFee = entryPx * qty * CFG.feeRate;

      pos = {
        side,
        entry: entryPx,
        origQty: qty,
        remaining: qty,
        slInitial: slPrice,
        slCurrent: slPrice,
        tp1,
        tp2,
        tp1Hit: false,
        tp2Hit: false,
        peakPrice: entryPx,
        entryFee,
        openTime: c.time,
      };
      reject.entered++;
      dayTrades++;
      daySummary[day].trades = dayTrades;
      signalLog.push({
        time: new Date(c.time).toISOString(),
        side,
        htfSlope: htf.slope,
        rsi: r,
        atr: a,
        slDist,
        qty,
        entry: entryPx,
      });
    }

    let eq = balance;
    if (pos) {
      const sm = pos.side === 'LONG' ? 1 : -1;
      eq += (c.close - pos.entry) * sm * pos.remaining;
    }
    equityCurve.push({ time: c.time, eq });
    if (eq > peakBal) peakBal = eq;
    const dd = ((peakBal - eq) / peakBal) * 100;
    if (dd > maxDD) maxDD = dd;
  }

  daySummary[currentDay].endBal = balance;

  return { trades, balance, maxDD, equityCurve, daySummary, signalLog, reject };
}

function printStats(res) {
  const { trades, balance, maxDD, daySummary, reject } = res;
  console.log('\n--- Signal rejection counts ---');
  for (const [k, v] of Object.entries(reject)) console.log('  ' + k.padEnd(14) + ' ' + v);
  const wins = trades.filter((t) => t.net > 0);
  const losses = trades.filter((t) => t.net <= 0);
  const grossP = wins.reduce((s, t) => s + t.net, 0);
  const grossL = Math.abs(losses.reduce((s, t) => s + t.net, 0));
  const pf = grossL > 0 ? grossP / grossL : Infinity;
  const totalFees = trades.reduce((s, t) => s + t.fee, 0);

  console.log('\n========== BACKTEST RESULTS ==========');
  console.log(`Starting balance:  $${CFG.startingBalance.toFixed(2)}`);
  console.log(`Ending balance:    $${balance.toFixed(2)}`);
  console.log(`Total PnL:         $${(balance - CFG.startingBalance).toFixed(2)} (${(((balance - CFG.startingBalance) / CFG.startingBalance) * 100).toFixed(2)}%)`);
  console.log(`Partial closes:    ${trades.length}  (each trade may have 1-3 partials)`);
  console.log(`Wins:              ${wins.length}`);
  console.log(`Losses:            ${losses.length}`);
  console.log(`Win rate:          ${trades.length > 0 ? ((wins.length / trades.length) * 100).toFixed(1) : 0}%`);
  console.log(`Profit factor:     ${pf === Infinity ? 'Inf' : pf.toFixed(2)}`);
  console.log(`Total fees:        $${totalFees.toFixed(2)}`);
  console.log(`Avg win:           $${wins.length > 0 ? (grossP / wins.length).toFixed(2) : 0}`);
  console.log(`Avg loss:          $${losses.length > 0 ? (-grossL / losses.length).toFixed(2) : 0}`);
  console.log(`Max drawdown:      ${maxDD.toFixed(2)}%`);

  const byOpen = new Map();
  for (const t of trades) {
    if (!byOpen.has(t.openedAt)) byOpen.set(t.openedAt, []);
    byOpen.get(t.openedAt).push(t);
  }
  const positions = Array.from(byOpen.values());
  console.log(`\n--- Unique positions: ${positions.length} ---`);
  const posNetPnls = positions.map((parts) => parts.reduce((s, p) => s + p.net, 0));
  const posWins = posNetPnls.filter((p) => p > 0).length;
  const posLosses = posNetPnls.filter((p) => p <= 0).length;
  console.log(`Position wins:     ${posWins}`);
  console.log(`Position losses:   ${posLosses}`);
  console.log(`Position win rate: ${positions.length > 0 ? ((posWins / positions.length) * 100).toFixed(1) : 0}%`);

  console.log('\n--- Partials by exit reason ---');
  const byReason = {};
  for (const t of trades) {
    if (!byReason[t.reason]) byReason[t.reason] = { n: 0, pnl: 0 };
    byReason[t.reason].n++;
    byReason[t.reason].pnl += t.net;
  }
  for (const [r, v] of Object.entries(byReason)) {
    console.log(`  ${r.padEnd(15)} ${v.n.toString().padStart(4)}  $${v.pnl.toFixed(2)}`);
  }

  const days = Object.keys(daySummary).sort();
  const tradingDays = days.filter((d) => daySummary[d].trades > 0);
  const green = tradingDays.filter((d) => daySummary[d].endBal > daySummary[d].startBal);
  console.log('\n--- Daily ---');
  console.log(`Total days:        ${days.length}`);
  console.log(`Trading days:      ${tradingDays.length}`);
  console.log(`Green days:        ${green.length}`);
  console.log(`Red days:          ${tradingDays.length - green.length}`);
  console.log(`Avg pos/day:       ${(positions.length / Math.max(1, tradingDays.length)).toFixed(1)}`);

  console.log('\n--- Day by day ---');
  for (const d of days) {
    const s = daySummary[d];
    if (s.trades === 0) continue;
    const pnl = s.endBal - s.startBal;
    const sign = pnl >= 0 ? '+' : '';
    console.log(`  ${d}  trades:${s.trades.toString().padStart(2)}  ${sign}$${pnl.toFixed(2)}  bal:$${s.endBal.toFixed(2)}`);
  }

  console.log('\n--- Last 15 positions ---');
  const last = positions.slice(-15);
  for (const parts of last) {
    const total = parts.reduce((s, p) => s + p.net, 0);
    const sign = total >= 0 ? '+' : '';
    const first = parts[0];
    const reasons = parts.map((p) => `${p.reason}:${p.net >= 0 ? '+' : ''}${p.net.toFixed(1)}`).join(' / ');
    console.log(`  ${first.openedAt.slice(0, 16).replace('T', ' ')} ${first.side} qty=${first.qty.toFixed(3)} → ${sign}$${total.toFixed(2)}  [${reasons}]`);
  }
}

const https = require('https');
const crypto = require('crypto');

async function getBingXCreds() {
  const apiKey = process.env.BINGX_API_KEY;
  const secretKey = process.env.BINGX_SECRET_KEY;
  if (!apiKey || !secretKey) throw new Error('Set your BingX data credentials');
  return { apiKey, secretKey };
}

function bingxGet(apiKey, secretKey, path, params) {
  return new Promise((resolve, reject) => {
    const ts = Date.now();
    const full = { ...params, timestamp: ts };
    const keys = Object.keys(full).sort();
    const paramStr = keys.map((k) => `${k}=${full[k]}`).join('&');
    const sig = crypto.createHmac('sha256', secretKey).update(paramStr).digest('hex');
    const req = https.request(
      { host: 'open-api-vst.bingx.com', path: path + '?' + paramStr + '&signature=' + sig, method: 'GET', headers: { 'X-BX-APIKEY': apiKey } },
      (res) => {
        let d = '';
        res.on('data', (c) => (d += c));
        res.on('end', () => {
          try { resolve(JSON.parse(d)); } catch (e) { reject(e); }
        });
      },
    );
    req.on('error', reject);
    req.end();
  });
}

async function fetchKlinesPaginated(creds, interval, maxPages = 25) {
  const all = new Map(); // time → bar
  let cursor = Date.now();
  for (let p = 0; p < maxPages; p++) {
    const resp = await bingxGet(creds.apiKey, creds.secretKey, '/openApi/swap/v3/quote/klines', {
      symbol: 'XAUT-USDT',
      interval,
      limit: 1440,
      endTime: cursor,
    });
    if (resp.code !== 0 || !resp.data || resp.data.length === 0) break;
    for (const k of resp.data) {
      all.set(parseInt(k.time), {
        time: parseInt(k.time),
        open: parseFloat(k.open),
        high: parseFloat(k.high),
        low: parseFloat(k.low),
        close: parseFloat(k.close),
        volume: parseFloat(k.volume),
      });
    }
    const minT = Math.min(...resp.data.map((k) => parseInt(k.time)));
    if (minT >= cursor - 1) break;
    cursor = minT - 1;
    await new Promise((r) => setTimeout(r, 150));
  }
  return Array.from(all.values()).sort((a, b) => a.time - b.time);
}

(async () => {
  const creds = await getBingXCreds();
  console.log('Fetching BingX klines (paginated)...');
  const m5 = await fetchKlinesPaginated(creds, '5m', 30);
  console.log(`Loaded ${m5.length} M5 candles from BingX`);
  console.log(`Range: ${new Date(m5[0].time).toISOString()} → ${new Date(m5[m5.length - 1].time).toISOString()}`);
  const days = (m5[m5.length - 1].time - m5[0].time) / (86400 * 1000);
  console.log(`Span: ${days.toFixed(1)} days`);

  const h1 = aggregateToH1(m5);
  console.log(`Aggregated ${h1.length} 1h candles for HTF trend`);

  const res = run(m5, h1);
  printStats(res);

  const fs = require('fs');
  fs.writeFileSync('./bt2_trades.json', JSON.stringify(res.trades, null, 2));
  fs.writeFileSync('./bt2_signals.json', JSON.stringify(res.signalLog, null, 2));
  console.log(`\nTrade log: ./bt2_trades.json, signals: ./bt2_signals.json`);
})().catch((e) => {
  console.error('FAIL:', e.message);
  console.error(e.stack);
  process.exit(1);
});
