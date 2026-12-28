#!/usr/bin/env node

const https = require('https');
const crypto = require('crypto');

function baseConfig() {
  return {
    startingBalance: Number(process.env.SIMULATED_BALANCE || 10000),
    riskPct: 3.0,
    feeRateTaker: 0.0005,
    feeRateMaker: 0.00025, // BingX maker is half taker
    slipTicks: 1,
    tickSize: 0.1,

    leverage: 20,
    maxNotionalSafetyPct: 50,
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

    tp1RR: 1.5,
    tp1Pct: 0.5,
    tp2RR: 3.0,
    tp2Pct: 0.3,
    trailAtrMult: 1.0,

    maxTradesDay: 10,
    dailyLossCapPct: 4.0,

    entryMode: 'taker', // 'taker' | 'maker_skip' | 'maker_market'
    makerFillBars: 6,   // how many M5 bars to wait for limit fill (~30 min)
  };
}

const VARIANTS = {
  V0_baseline:    { ...baseConfig() },
  V1_lev10:       { ...baseConfig(), leverage: 10 },
  V2_maker_skip:  { ...baseConfig(), leverage: 10, entryMode: 'maker_skip' },
  V3_maker_mkt:   { ...baseConfig(), leverage: 10, entryMode: 'maker_market' },
  V4_h1_strict:   { ...baseConfig(), leverage: 10, entryMode: 'maker_market', htfSlopeThresholdPct: 0.15 },
  V5_singleTP:    { ...baseConfig(), leverage: 10, entryMode: 'maker_market', tp1RR: 2.5, tp1Pct: 1.0, tp2RR: 99, tp2Pct: 0, trailAtrMult: 0 },
  V6_h1_singleTP: { ...baseConfig(), leverage: 10, entryMode: 'maker_market', htfSlopeThresholdPct: 0.15, tp1RR: 2.5, tp1Pct: 1.0, tp2RR: 99, tp2Pct: 0, trailAtrMult: 0 },
  V7_h1_v_strict: { ...baseConfig(), leverage: 10, entryMode: 'maker_market', htfSlopeThresholdPct: 0.30, riskPct: 2.0, tp1RR: 2.5, tp1Pct: 1.0, tp2RR: 99, tp2Pct: 0, trailAtrMult: 0 },
  V8_meanrev:     { ...baseConfig(), leverage: 10, entryMode: 'maker_market', strategyMode: 'meanrev', rsiMin: 0, rsiMax: 100, htfSlopeThresholdPct: 999, tp1RR: 1.5, tp1Pct: 1.0, tp2RR: 99, tp2Pct: 0, trailAtrMult: 0 },


  V9_v7_inverted: { ...baseConfig(), leverage: 10, entryMode: 'maker_market', htfSlopeThresholdPct: 0.30, riskPct: 2.0, tp1RR: 2.5, tp1Pct: 1.0, tp2RR: 99, tp2Pct: 0, trailAtrMult: 0, invertSide: true },
};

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

async function fetchKlines(creds, interval, maxPages = 30) {
  const all = new Map();
  let cursor = Date.now();
  for (let p = 0; p < maxPages; p++) {
    const resp = await bingxGet(creds.apiKey, creds.secretKey, '/openApi/swap/v3/quote/klines', {
      symbol: 'XAUT-USDT', interval, limit: 1440, endTime: cursor,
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

function ema(values, period) {
  const k = 2 / (period + 1); const out = new Array(values.length).fill(null);
  let prev = null, sum = 0;
  for (let i = 0; i < values.length; i++) {
    if (i < period - 1) { sum += values[i]; continue; }
    if (i === period - 1) { sum += values[i]; prev = sum / period; out[i] = prev; continue; }
    prev = values[i] * k + prev * (1 - k); out[i] = prev;
  }
  return out;
}

function rsi(closes, period) {
  const out = new Array(closes.length).fill(null);
  if (closes.length < period + 1) return out;
  let g = 0, l = 0;
  for (let i = 1; i <= period; i++) { const d = closes[i] - closes[i - 1]; if (d >= 0) g += d; else l += -d; }
  let avgG = g / period, avgL = l / period;
  out[period] = 100 - 100 / (1 + (avgL === 0 ? 100 : avgG / avgL));
  for (let i = period + 1; i < closes.length; i++) {
    const d = closes[i] - closes[i - 1];
    const gi = d > 0 ? d : 0; const li = d < 0 ? -d : 0;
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

function swingLow(c, idx, lb) { let lo = Infinity; for (let i = Math.max(0, idx - lb + 1); i <= idx; i++) if (c[i].low < lo) lo = c[i].low; return lo; }
function swingHigh(c, idx, lb) { let hi = -Infinity; for (let i = Math.max(0, idx - lb + 1); i <= idx; i++) if (c[i].high > hi) hi = c[i].high; return hi; }

function aggregateToH1(m5) {
  const m = new Map();
  for (const c of m5) {
    const h = Math.floor(c.time / 3600000) * 3600000;
    if (!m.has(h)) m.set(h, { time: h, open: c.open, high: c.high, low: c.low, close: c.close, volume: c.volume });
    else { const x = m.get(h); x.high = Math.max(x.high, c.high); x.low = Math.min(x.low, c.low); x.close = c.close; x.volume += c.volume; }
  }
  return Array.from(m.values()).sort((a, b) => a.time - b.time);
}

function run(m5, h1, CFG) {
  const closes = m5.map((c) => c.close);
  const emaFast = ema(closes, CFG.m5EmaFast);
  const rsiArr = rsi(closes, CFG.rsiPeriod);
  const atrArr = atr(m5, CFG.atrPeriod);
  const h1Closes = h1.map((c) => c.close);
  const h1Ema = ema(h1Closes, CFG.htfEmaPeriod);

  function htfDirAt(timeMs) {
    let li = -1;
    for (let i = 0; i < h1.length; i++) { if (h1[i].time > timeMs) break; li = i; }
    if (li < CFG.htfEmaPeriod + CFG.htfSlopeLookbackHours) return 'FLAT';
    const nowE = h1Ema[li], thenE = h1Ema[li - CFG.htfSlopeLookbackHours];
    if (nowE === null || thenE === null) return 'FLAT';
    const slope = ((nowE - thenE) / thenE) * 100;
    if (slope > CFG.htfSlopeThresholdPct) return 'LONG';
    if (slope < -CFG.htfSlopeThresholdPct) return 'SHORT';
    return 'FLAT';
  }

  let balance = CFG.startingBalance;
  let peakBal = balance, maxDD = 0;
  const trades = [];
  let pos = null;
  let currentDay = null, dayStartBal = balance, dayTrades = 0, dayLocked = false;
  const reject = { entered: 0, skipped_no_fill: 0, market_fallback: 0 };
  const dayBal = {};

  function recordDay(d, bal) {
    if (!dayBal[d]) dayBal[d] = { startBal: bal, endBal: bal };
    dayBal[d].endBal = bal;
  }

  function closeExit(price, qty, reason, time, isMaker) {
    const sm = pos.side === 'LONG' ? 1 : -1;
    const gross = (price - pos.entry) * sm * qty;
    const exitFee = price * qty * (isMaker ? CFG.feeRateMaker : CFG.feeRateTaker);
    const entryFeePortion = (pos.entryFee * qty) / pos.origQty;
    const net = gross - exitFee - entryFeePortion;
    balance += net;
    trades.push({
      side: pos.side, entry: pos.entry, exit: price, qty,
      gross: +gross.toFixed(4), fee: +(-(exitFee + entryFeePortion)).toFixed(4),
      net: +net.toFixed(4), reason, openTime: pos.openTime, closeTime: time,
    });
    pos.remaining -= qty;
  }

  function tryMakerFill(side, limitPrice, startIdx) {
    const maxBars = CFG.makerFillBars;
    for (let j = 0; j < maxBars && startIdx + j < m5.length; j++) {
      const b = m5[startIdx + j];
      if (side === 'LONG' && b.low <= limitPrice) return { filled: true, fillIdx: startIdx + j, makerFee: true };
      if (side === 'SHORT' && b.high >= limitPrice) return { filled: true, fillIdx: startIdx + j, makerFee: true };
    }
    return { filled: false };
  }

  const startIdx = Math.max(CFG.m5EmaSlow, CFG.rsiPeriod + 1, CFG.atrPeriod, 21);
  for (let i = startIdx; i < m5.length; i++) {
    const c = m5[i];
    const day = new Date(c.time).toISOString().slice(0, 10);
    if (currentDay !== day) {
      currentDay = day;
      dayStartBal = balance;
      dayTrades = 0;
      dayLocked = false;
      recordDay(day, balance);
    }
    if (((balance - dayStartBal) / dayStartBal) * 100 <= -CFG.dailyLossCapPct) dayLocked = true;

    if (pos) {
      const barLo = c.low, barHi = c.high;
      if (pos.side === 'LONG') pos.peakPrice = Math.max(pos.peakPrice, barHi);
      else pos.peakPrice = Math.min(pos.peakPrice, barLo);

      let hitSL = false;
      if (pos.side === 'LONG' && barLo <= pos.slCurrent) hitSL = true;
      if (pos.side === 'SHORT' && barHi >= pos.slCurrent) hitSL = true;

      if (hitSL) {
        const exitPx = pos.side === 'LONG' ? pos.slCurrent - CFG.slipTicks * CFG.tickSize : pos.slCurrent + CFG.slipTicks * CFG.tickSize;
        const reason = pos.tp1Hit ? (pos.tp2Hit ? 'trailing' : 'breakeven') : 'SL';
        closeExit(exitPx, pos.remaining, reason, c.time, false);
        pos = null;
      } else {
        if (!pos.tp1Hit) {
          const hit = pos.side === 'LONG' ? barHi >= pos.tp1 : barLo <= pos.tp1;
          if (hit) {
            const closeQty = +(pos.origQty * CFG.tp1Pct).toFixed(4);
            closeExit(pos.tp1, closeQty, 'TP1', c.time, false);
            pos.tp1Hit = true;
            const feeBuf = (pos.entry * CFG.feeRateTaker * 2) / Math.max(pos.remaining, 0.001);
            pos.slCurrent = pos.side === 'LONG' ? pos.entry + feeBuf : pos.entry - feeBuf;
          }
        }
        if (pos && pos.tp1Hit && !pos.tp2Hit && CFG.tp2Pct > 0) {
          const hit = pos.side === 'LONG' ? barHi >= pos.tp2 : barLo <= pos.tp2;
          if (hit) {
            const closeQty = +(pos.origQty * CFG.tp2Pct).toFixed(4);
            closeExit(pos.tp2, Math.min(closeQty, pos.remaining), 'TP2', c.time, false);
            pos.tp2Hit = true;
          }
        }
        if (pos && pos.tp2Hit && CFG.trailAtrMult > 0) {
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
      const ef = emaFast[i], r = rsiArr[i], a = atrArr[i];
      if (ef === null || r === null || a === null) continue;
      if (a < CFG.minAtrAbs) continue;

      let side = null;

      if (CFG.strategyMode === 'meanrev') {


        if (r < 20) side = 'LONG';
        else if (r > 80) side = 'SHORT';
        else continue;
      } else {

        const htfDir = htfDirAt(c.time);
        if (htfDir === 'FLAT') continue;
        const prev = m5[i - 1], prevEf = emaFast[i - 1];
        if (prevEf === null) continue;
        const touchedEma = htfDir === 'LONG' ? prev.low <= prevEf : prev.high >= prevEf;
        if (!touchedEma) continue;
        const aboveEma = c.close > ef, belowEma = c.close < ef;
        if (htfDir === 'LONG' && aboveEma) side = 'LONG';
        if (htfDir === 'SHORT' && belowEma) side = 'SHORT';
        if (!side) continue;
        if (r < CFG.rsiMin || r > CFG.rsiMax) continue;
      }

      if (CFG.invertSide) side = side === 'LONG' ? 'SHORT' : 'LONG';

      let slPx;
      if (side === 'LONG') slPx = swingLow(m5, i, CFG.swingLookback) - 0.1 * a;
      else slPx = swingHigh(m5, i, CFG.swingLookback) + 0.1 * a;
      const slDistStruct = Math.abs(c.close - slPx);
      const slDistMin = Math.max(a * CFG.minSlAtrMult, CFG.minSlDistAbs);
      const slDist = Math.max(slDistStruct, slDistMin);
      if (slDist > a * CFG.maxSlAtrMult) continue;

      const riskAmt = balance * (CFG.riskPct / 100);
      let qty = riskAmt / slDist;
      const maxNotional = balance * CFG.leverage * (CFG.maxNotionalSafetyPct / 100);
      const maxQty = maxNotional / c.close;
      if (qty > maxQty) qty = maxQty;
      qty = Math.floor(qty * 1000) / 1000;
      if (qty < 0.001) continue;

      let entryPx, isMakerEntry, entryIdx = i;
      if (CFG.entryMode === 'taker') {
        entryPx = side === 'LONG' ? c.close + CFG.slipTicks * CFG.tickSize : c.close - CFG.slipTicks * CFG.tickSize;
        isMakerEntry = false;
      } else {

        const limitPrice = side === 'LONG' ? c.close - CFG.slipTicks * CFG.tickSize : c.close + CFG.slipTicks * CFG.tickSize;
        const fill = tryMakerFill(side, limitPrice, i + 1);
        if (fill.filled) {
          entryPx = limitPrice;
          isMakerEntry = true;
          entryIdx = fill.fillIdx;
        } else {
          if (CFG.entryMode === 'maker_skip') { reject.skipped_no_fill++; continue; }

          if (i + CFG.makerFillBars + 1 >= m5.length) continue;
          const fallbackBar = m5[i + CFG.makerFillBars];
          entryPx = side === 'LONG' ? fallbackBar.close + CFG.slipTicks * CFG.tickSize : fallbackBar.close - CFG.slipTicks * CFG.tickSize;
          isMakerEntry = false;
          entryIdx = i + CFG.makerFillBars;
          reject.market_fallback++;
        }
      }

      const slPrice = side === 'LONG' ? entryPx - slDist : entryPx + slDist;
      const tp1 = side === 'LONG' ? entryPx + slDist * CFG.tp1RR : entryPx - slDist * CFG.tp1RR;
      const tp2 = side === 'LONG' ? entryPx + slDist * CFG.tp2RR : entryPx - slDist * CFG.tp2RR;
      const entryFee = entryPx * qty * (isMakerEntry ? CFG.feeRateMaker : CFG.feeRateTaker);

      pos = {
        side, entry: entryPx, origQty: qty, remaining: qty,
        slInitial: slPrice, slCurrent: slPrice, tp1, tp2,
        tp1Hit: false, tp2Hit: false, peakPrice: entryPx,
        entryFee, openTime: m5[entryIdx].time, isMakerEntry,
      };
      dayTrades++;
      reject.entered++;


    }

    let eq = balance;
    if (pos) { const sm = pos.side === 'LONG' ? 1 : -1; eq += (c.close - pos.entry) * sm * pos.remaining; }
    if (eq > peakBal) peakBal = eq;
    const dd = ((peakBal - eq) / peakBal) * 100;
    if (dd > maxDD) maxDD = dd;
    recordDay(day, balance);
  }

  return { trades, balance, maxDD, reject, dayBal };
}

(async () => {
  console.log('Fetching BingX klines...');
  const creds = await getBingXCreds();
  const m5 = await fetchKlines(creds, '5m', 30);
  console.log(`Got ${m5.length} M5 candles`);
  console.log(`Range: ${new Date(m5[0].time).toISOString()} → ${new Date(m5[m5.length - 1].time).toISOString()}`);
  const days = (m5[m5.length - 1].time - m5[0].time) / 86400000;
  console.log(`Span: ${days.toFixed(1)} days`);
  const h1 = aggregateToH1(m5);
  console.log(`${h1.length} H1 bars\n`);

  const results = [];
  for (const [name, cfg] of Object.entries(VARIANTS)) {
    const r = run(m5, h1, cfg);
    const wins = r.trades.filter((t) => t.net > 0).length;
    const losses = r.trades.filter((t) => t.net <= 0).length;
    const winRate = r.trades.length > 0 ? (wins / r.trades.length) * 100 : 0;
    const totalFees = r.trades.reduce((s, t) => s + t.fee, 0);
    const positions = new Set(r.trades.map((t) => t.openTime)).size;
    results.push({
      name,
      cfg,
      finalBal: r.balance,
      pnl: r.balance - cfg.startingBalance,
      pnlPct: ((r.balance - cfg.startingBalance) / cfg.startingBalance) * 100,
      partials: r.trades.length,
      positions,
      winRate,
      maxDD: r.maxDD,
      fees: totalFees,
      entered: r.reject.entered,
      skipped: r.reject.skipped_no_fill,
      mktFallback: r.reject.market_fallback,
    });
  }

  console.log('========== VARIANT COMPARISON ==========');
  console.log('Name             Pos  WR%   FinalBal   PnL       PnL%      Fees       MaxDD%  Skipped  MktFB');
  console.log('---------------- ---  ----  ---------  --------  --------  ---------  ------  -------  -----');
  for (const r of results) {
    const pad = (s, n) => String(s).padEnd(n);
    const pn = (n, w) => (n >= 0 ? '+' : '') + n.toFixed(2).padStart(w - 1);
    console.log(
      pad(r.name, 16),
      String(r.positions).padStart(3),
      r.winRate.toFixed(1).padStart(5),
      pn(r.finalBal, 10),
      pn(r.pnl, 9),
      pn(r.pnlPct, 9) + '%',
      pn(r.fees, 10),
      r.maxDD.toFixed(1).padStart(6) + '%',
      String(r.skipped).padStart(7),
      String(r.mktFallback).padStart(5),
    );
  }
  console.log('\n--- variant config notes ---');
  console.log('V0 baseline: lev=20, taker, tp1=1.5R, tp2=3R, partials, current Variant 2');
  console.log('V1 lev10: V0 + leverage 10x (smaller positions, smaller fees)');
  console.log('V2 maker_skip: V1 + maker entries, cancel if not filled in 6 bars');
  console.log('V3 maker_mkt: V1 + maker entries, MARKET fallback if not filled');
  console.log('V4 h1_strict: V3 + HTF slope threshold 0.15% (only clean trends)');
  console.log('V5 singleTP: V3 + tp=2.5R single close, no partials, no trailing');
  console.log('V6 h1+singleTP: V3 + HTF 0.15% + tp=2.5R single close');

  require('fs').writeFileSync('./bt_multi_results.json', JSON.stringify(results.map((r) => ({ ...r, cfg: undefined })), null, 2));
  console.log('\nResults saved to ./bt_multi_results.json');
})().catch((e) => { console.error('FAIL:', e.message, e.stack); process.exit(1); });
