#!/usr/bin/env node

const https = require('https');
const crypto = require('crypto');

const CONFIG = {
  startingBalance: Number(process.env.SIMULATED_BALANCE || 10000),
  riskPct: 2.0,
  commissionRate: 0.0005, // 0.05% per side → 0.1% round-trip
  slippageTicks: 1,
  tickSize: 0.1,

  htfEmaPeriod: 50,
  htfSlopeLookbackHours: 4,
  htfSlopeThresholdPct: 0.3,

  m5EmaFast: 20,
  m5EmaSlow: 50,
  rsiPeriod: 14,
  rsiMin: 40,
  rsiMax: 60,
  atrPeriod: 14,

  swingLookback: 5,
  minSlAtrMult: 1.0,
  maxSlAtrMult: 2.0,

  tp1SlMult: 1.5,
  tp1ClosePct: 0.5,
  tp2SlMult: 3.0,
  tp2ClosePct: 0.3,
  trailAtrMult: 1.0,

  maxTradesPerDay: 6,
  dailyLossCapPct: 4.0,
  maxConcurrent: 1,
};

async function getCreds() {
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
      {
        host: 'open-api-vst.bingx.com',
        path: path + '?' + paramStr + '&signature=' + sig,
        method: 'GET',
        headers: { 'X-BX-APIKEY': apiKey },
      },
      (res) => {
        let d = '';
        res.on('data', (c) => (d += c));
        res.on('end', () => {
          try {
            const j = JSON.parse(d);
            if (j.code !== 0) return reject(new Error(`${j.code}: ${j.msg}`));
            resolve(j.data);
          } catch (e) {
            reject(e);
          }
        });
      },
    );
    req.on('error', reject);
    req.end();
  });
}

async function fetchKlines(creds, interval, totalCandles) {

  const all = [];
  let endTime = Date.now();
  const limit = 500;
  while (all.length < totalCandles) {
    const data = await bingxGet(creds.apiKey, creds.secretKey, '/openApi/swap/v3/quote/klines', {
      symbol: 'XAUT-USDT',
      interval,
      limit,
      endTime,
    });
    if (!data || data.length === 0) break;
    for (const k of data) {
      all.push({
        time: parseInt(k.time),
        open: parseFloat(k.open),
        high: parseFloat(k.high),
        low: parseFloat(k.low),
        close: parseFloat(k.close),
        volume: parseFloat(k.volume),
      });
    }

    const earliestTime = Math.min(...data.map((k) => parseInt(k.time)));
    endTime = earliestTime - 1;
    await new Promise((r) => setTimeout(r, 200));
    if (data.length < limit) break;
  }

  const seen = new Set();
  const sorted = all
    .filter((k) => {
      if (seen.has(k.time)) return false;
      seen.add(k.time);
      return true;
    })
    .sort((a, b) => a.time - b.time);
  return sorted;
}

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
  let gain = 0;
  let loss = 0;
  for (let i = 1; i <= period; i++) {
    const d = closes[i] - closes[i - 1];
    if (d >= 0) gain += d;
    else loss += -d;
  }
  let avgG = gain / period;
  let avgL = loss / period;
  out[period] = 100 - 100 / (1 + (avgL === 0 ? 100 : avgG / avgL));
  for (let i = period + 1; i < closes.length; i++) {
    const d = closes[i] - closes[i - 1];
    const g = d > 0 ? d : 0;
    const l = d < 0 ? -d : 0;
    avgG = (avgG * (period - 1) + g) / period;
    avgL = (avgL * (period - 1) + l) / period;
    out[i] = 100 - 100 / (1 + (avgL === 0 ? 100 : avgG / avgL));
  }
  return out;
}

function atr(candles, period) {
  const trs = [];
  for (let i = 0; i < candles.length; i++) {
    if (i === 0) {
      trs.push(candles[i].high - candles[i].low);
    } else {
      const prev = candles[i - 1].close;
      const tr = Math.max(
        candles[i].high - candles[i].low,
        Math.abs(candles[i].high - prev),
        Math.abs(candles[i].low - prev),
      );
      trs.push(tr);
    }
  }
  const out = new Array(candles.length).fill(null);
  if (trs.length < period) return out;
  let sum = 0;
  for (let i = 0; i < period; i++) sum += trs[i];
  out[period - 1] = sum / period;
  for (let i = period; i < trs.length; i++) {
    out[i] = (out[i - 1] * (period - 1) + trs[i]) / period;
  }
  return out;
}

function swingLow(candles, idx, lookback) {
  let lo = Infinity;
  const start = Math.max(0, idx - lookback + 1);
  for (let i = start; i <= idx; i++) {
    if (candles[i].low < lo) lo = candles[i].low;
  }
  return lo;
}
function swingHigh(candles, idx, lookback) {
  let hi = -Infinity;
  const start = Math.max(0, idx - lookback + 1);
  for (let i = start; i <= idx; i++) {
    if (candles[i].high > hi) hi = candles[i].high;
  }
  return hi;
}

function buildHtfTrend(h1Candles) {
  const closes = h1Candles.map((c) => c.close);
  const ema50 = ema(closes, CONFIG.htfEmaPeriod);

  return h1Candles.map((c, i) => {
    if (i < CONFIG.htfEmaPeriod + CONFIG.htfSlopeLookbackHours) {
      return { time: c.time, direction: 'FLAT', ema50: ema50[i] };
    }
    const now = ema50[i];
    const then = ema50[i - CONFIG.htfSlopeLookbackHours];
    if (now === null || then === null) return { time: c.time, direction: 'FLAT', ema50: now };
    const slopePct = ((now - then) / then) * 100;
    let dir = 'FLAT';
    if (slopePct > CONFIG.htfSlopeThresholdPct) dir = 'LONG';
    else if (slopePct < -CONFIG.htfSlopeThresholdPct) dir = 'SHORT';
    return { time: c.time, direction: dir, ema50: now, slopePct };
  });
}

function getHtfDirectionAt(htfTrend, m5Time) {

  let dir = 'FLAT';
  for (let i = 0; i < htfTrend.length; i++) {
    if (htfTrend[i].time > m5Time) break;
    dir = htfTrend[i].direction;
  }
  return dir;
}

function runBacktest(m5Candles, htfTrend) {
  const closes = m5Candles.map((c) => c.close);
  const volumes = m5Candles.map((c) => c.volume);
  const emaFast = ema(closes, CONFIG.m5EmaFast);
  const emaSlow = ema(closes, CONFIG.m5EmaSlow);
  const rsiArr = rsi(closes, CONFIG.rsiPeriod);
  const atrArr = atr(m5Candles, CONFIG.atrPeriod);

  const volMa = new Array(closes.length).fill(null);
  for (let i = 19; i < volumes.length; i++) {
    let s = 0;
    for (let j = i - 19; j <= i; j++) s += volumes[j];
    volMa[i] = s / 20;
  }

  let balance = CONFIG.startingBalance;
  const peakBalance = { v: balance };
  let maxDD = 0;
  const trades = [];
  const equityCurve = [];

  let position = null; // {side, entry, qty, slInitial, tp1, tp2, remaining, peakSinceEntry, tp1Hit, tp2Hit, entryIdx, entryFee}

  let currentDay = null;
  let dayStartBalance = balance;
  let dayTradesCount = 0;
  let dayLocked = false; // hit daily loss cap

  const daySummary = {};

  function recordDay(day, endBal) {
    if (!daySummary[day]) daySummary[day] = { startBal: dayStartBalance, endBal, trades: dayTradesCount, pnl: endBal - dayStartBalance };
    else {
      daySummary[day].endBal = endBal;
      daySummary[day].trades = dayTradesCount;
      daySummary[day].pnl = endBal - daySummary[day].startBal;
    }
  }

  function closePortion(price, qty, reason, time, isWinPartial) {
    const sideMul = position.side === 'LONG' ? 1 : -1;
    const grossPnl = (price - position.entry) * sideMul * qty;
    const exitFee = -price * qty * CONFIG.commissionRate;

    const entryFeePortion = position.entryFee * (qty / position.origQty);
    const netPnl = grossPnl + exitFee + entryFeePortion;
    balance += netPnl;
    trades.push({
      side: position.side,
      entry: position.entry,
      exit: price,
      qty,
      grossPnl: +grossPnl.toFixed(4),
      fee: +(exitFee + entryFeePortion).toFixed(4),
      netPnl: +netPnl.toFixed(4),
      reason,
      openedAt: new Date(position.openTime).toISOString(),
      closedAt: new Date(time).toISOString(),
      durMin: Math.round((time - position.openTime) / 60000),
    });
    position.remaining -= qty;
    return netPnl;
  }

  function hardCloseAt(price, reason, time) {
    const pnl = closePortion(price, position.remaining, reason, time, false);
    position = null;
    return pnl;
  }

  const startIdx = Math.max(CONFIG.m5EmaSlow, CONFIG.rsiPeriod + 1, CONFIG.atrPeriod, 21);

  for (let i = startIdx; i < m5Candles.length; i++) {
    const c = m5Candles[i];
    const day = new Date(c.time).toISOString().slice(0, 10);

    if (currentDay !== day) {
      if (currentDay !== null) recordDay(currentDay, balance);
      currentDay = day;
      dayStartBalance = balance;
      dayTradesCount = 0;
      dayLocked = false;
    }

    const dayPnlPct = ((balance - dayStartBalance) / dayStartBalance) * 100;
    if (dayPnlPct <= -CONFIG.dailyLossCapPct) dayLocked = true;

    if (position) {

      const barLo = c.low;
      const barHi = c.high;

      if (position.side === 'LONG' && barHi > position.peakSinceEntry) position.peakSinceEntry = barHi;
      if (position.side === 'SHORT' && barLo < position.peakSinceEntry) position.peakSinceEntry = barLo;

      const sl = position.slCurrent;
      const tp1 = position.tp1;
      const tp2 = position.tp2;

      let hitSL = false;
      let hitTp1 = false;
      let hitTp2 = false;

      if (position.side === 'LONG') {
        if (barLo <= sl) hitSL = true;
        if (!hitSL && !position.tp1Hit && barHi >= tp1) hitTp1 = true;
        if (!hitSL && position.tp1Hit && !position.tp2Hit && barHi >= tp2) hitTp2 = true;
      } else {
        if (barHi >= sl) hitSL = true;
        if (!hitSL && !position.tp1Hit && barLo <= tp1) hitTp1 = true;
        if (!hitSL && position.tp1Hit && !position.tp2Hit && barLo <= tp2) hitTp2 = true;
      }

      if (hitSL) {

        const slPrice = sl - (position.side === 'LONG' ? CONFIG.slippageTicks * CONFIG.tickSize : -CONFIG.slippageTicks * CONFIG.tickSize);
        hardCloseAt(slPrice, position.tp1Hit ? 'trailing/breakeven' : 'SL', c.time);
        dayTradesCount++;
      } else {
        if (hitTp1) {
          const tp1Price = tp1; // assume fill at TP1 level
          const closeQty = position.origQty * CONFIG.tp1ClosePct;
          closePortion(tp1Price, closeQty, 'TP1', c.time, true);
          position.tp1Hit = true;

          const feeBuffer = (position.entry * CONFIG.commissionRate * 2) / position.remaining;
          if (position.side === 'LONG') position.slCurrent = position.entry + feeBuffer;
          else position.slCurrent = position.entry - feeBuffer;
        }
        if (hitTp2 && position) {
          const tp2Price = tp2;
          const closeQty = position.origQty * CONFIG.tp2ClosePct;
          closePortion(tp2Price, closeQty, 'TP2', c.time, true);
          position.tp2Hit = true;

          const curAtr = atrArr[i] || 1.0;
          if (position.side === 'LONG') {
            position.trailLevel = position.peakSinceEntry - curAtr * CONFIG.trailAtrMult;
            position.slCurrent = Math.max(position.slCurrent, position.trailLevel);
          } else {
            position.trailLevel = position.peakSinceEntry + curAtr * CONFIG.trailAtrMult;
            position.slCurrent = Math.min(position.slCurrent, position.trailLevel);
          }
        }

        if (position && position.tp2Hit) {
          const curAtr = atrArr[i] || 1.0;
          if (position.side === 'LONG') {
            const newTrail = position.peakSinceEntry - curAtr * CONFIG.trailAtrMult;
            if (newTrail > position.slCurrent) position.slCurrent = newTrail;
          } else {
            const newTrail = position.peakSinceEntry + curAtr * CONFIG.trailAtrMult;
            if (newTrail < position.slCurrent) position.slCurrent = newTrail;
          }
        }

        if (position && position.remaining < 0.0001) {
          position = null;
        }
      }
    }

    if (!position && !dayLocked && dayTradesCount < CONFIG.maxTradesPerDay) {
      const ef = emaFast[i];
      const r = rsiArr[i];
      const a = atrArr[i];
      const vMa = volMa[i];
      if (ef === null || r === null || a === null || vMa === null) continue;

      const htfDir = getHtfDirectionAt(htfTrend, c.time);
      if (htfDir === 'FLAT') continue;

      const prev = m5Candles[i - 1];
      const touchedEma = htfDir === 'LONG' ? prev.low <= emaFast[i - 1] : prev.high >= emaFast[i - 1];
      if (!touchedEma) continue;

      const bullishClose = c.close > c.open;
      const bearishClose = c.close < c.open;
      const aboveEma = c.close > ef;
      const belowEma = c.close < ef;

      let side = null;
      if (htfDir === 'LONG' && aboveEma && bullishClose) side = 'LONG';
      if (htfDir === 'SHORT' && belowEma && bearishClose) side = 'SHORT';
      if (!side) continue;

      if (r < CONFIG.rsiMin || r > CONFIG.rsiMax) continue;

      if (c.volume < vMa * 1.2) continue;

      let structSl;
      if (side === 'LONG') {
        structSl = swingLow(m5Candles, i, CONFIG.swingLookback) - 0.1 * a;
      } else {
        structSl = swingHigh(m5Candles, i, CONFIG.swingLookback) + 0.1 * a;
      }
      const atrSlDist = a * CONFIG.minSlAtrMult;
      const structSlDist = Math.abs(c.close - structSl);
      const slDist = Math.max(structSlDist, atrSlDist);
      if (slDist > a * CONFIG.maxSlAtrMult) continue; // reject trades with too-wide SL

      const riskAmount = balance * (CONFIG.riskPct / 100);
      let qty = riskAmount / slDist;

      qty = Math.floor(qty * 1000) / 1000;
      if (qty <= 0.001) continue;

      const entryPrice =
        side === 'LONG'
          ? c.close + CONFIG.slippageTicks * CONFIG.tickSize
          : c.close - CONFIG.slippageTicks * CONFIG.tickSize;

      const entryFee = -entryPrice * qty * CONFIG.commissionRate;
      balance += entryFee; // deduct entry fee immediately... NO wait, track it separately

      balance -= entryFee * -1; // undo, we'll account on close


      const slPrice = side === 'LONG' ? entryPrice - slDist : entryPrice + slDist;
      const tp1Price =
        side === 'LONG' ? entryPrice + slDist * CONFIG.tp1SlMult : entryPrice - slDist * CONFIG.tp1SlMult;
      const tp2Price =
        side === 'LONG' ? entryPrice + slDist * CONFIG.tp2SlMult : entryPrice - slDist * CONFIG.tp2SlMult;

      position = {
        side,
        entry: entryPrice,
        origQty: qty,
        remaining: qty,
        slInitial: slPrice,
        slCurrent: slPrice,
        tp1: tp1Price,
        tp2: tp2Price,
        tp1Hit: false,
        tp2Hit: false,
        peakSinceEntry: entryPrice,
        entryFee,
        openTime: c.time,
        entryIdx: i,
      };
      dayTradesCount++;
    }

    let equity = balance;
    if (position) {
      const sideMul = position.side === 'LONG' ? 1 : -1;
      equity += (c.close - position.entry) * sideMul * position.remaining;
    }
    equityCurve.push({ time: c.time, equity });
    if (equity > peakBalance.v) peakBalance.v = equity;
    const dd = ((peakBalance.v - equity) / peakBalance.v) * 100;
    if (dd > maxDD) maxDD = dd;
  }

  if (currentDay) recordDay(currentDay, balance);

  return { trades, balance, maxDD, equityCurve, daySummary };
}

function printStats(result) {
  const { trades, balance, maxDD, daySummary } = result;
  const startBal = CONFIG.startingBalance;
  const wins = trades.filter((t) => t.netPnl > 0);
  const losses = trades.filter((t) => t.netPnl <= 0);
  const totalFees = trades.reduce((s, t) => s + t.fee, 0);
  const grossProfit = wins.reduce((s, t) => s + t.netPnl, 0);
  const grossLoss = Math.abs(losses.reduce((s, t) => s + t.netPnl, 0));
  const profitFactor = grossLoss > 0 ? grossProfit / grossLoss : Infinity;

  console.log('\n===== BACKTEST RESULTS =====');
  console.log(`Period: ${trades.length > 0 ? trades[0].openedAt.slice(0, 10) : '?'} → ${trades.length > 0 ? trades[trades.length - 1].closedAt.slice(0, 10) : '?'}`);
  console.log(`Starting balance:   $${startBal.toFixed(2)}`);
  console.log(`Final balance:      $${balance.toFixed(2)}`);
  console.log(`Total PnL:          $${(balance - startBal).toFixed(2)} (${(((balance - startBal) / startBal) * 100).toFixed(2)}%)`);
  console.log(`Total trades:       ${trades.length} (${wins.length} wins, ${losses.length} losses)`);
  console.log(`Win rate:           ${trades.length > 0 ? ((wins.length / trades.length) * 100).toFixed(1) : 0}%`);
  console.log(`Profit factor:      ${profitFactor === Infinity ? 'Inf' : profitFactor.toFixed(2)}`);
  console.log(`Total fees paid:    $${totalFees.toFixed(2)}`);
  console.log(`Avg win:            $${wins.length > 0 ? (grossProfit / wins.length).toFixed(2) : 0}`);
  console.log(`Avg loss:           $${losses.length > 0 ? (-grossLoss / losses.length).toFixed(2) : 0}`);
  console.log(`Best trade:         $${trades.length > 0 ? Math.max(...trades.map((t) => t.netPnl)).toFixed(2) : 0}`);
  console.log(`Worst trade:        $${trades.length > 0 ? Math.min(...trades.map((t) => t.netPnl)).toFixed(2) : 0}`);
  console.log(`Max drawdown:       ${maxDD.toFixed(2)}%`);

  console.log(`\n--- By exit reason ---`);
  const byReason = {};
  for (const t of trades) {
    if (!byReason[t.reason]) byReason[t.reason] = { count: 0, pnl: 0 };
    byReason[t.reason].count++;
    byReason[t.reason].pnl += t.netPnl;
  }
  for (const [r, v] of Object.entries(byReason)) {
    console.log(`  ${r.padEnd(20)} ${v.count.toString().padStart(4)} trades, pnl $${v.pnl.toFixed(2)}`);
  }

  const days = Object.keys(daySummary).sort();
  const tradingDays = days.filter((d) => daySummary[d].trades > 0);
  const greenDays = tradingDays.filter((d) => daySummary[d].pnl > 0);
  console.log(`\n--- Daily summary ---`);
  console.log(`Trading days: ${tradingDays.length} (${greenDays.length} green, ${tradingDays.length - greenDays.length} red)`);
  console.log(`Avg trades/day: ${(trades.length / Math.max(1, tradingDays.length)).toFixed(1)}`);

  console.log(`\n--- Last 10 trades ---`);
  const last = trades.slice(-10);
  for (const t of last) {
    const sign = t.netPnl >= 0 ? '+' : '';
    console.log(
      `  ${t.closedAt.slice(0, 16).replace('T', ' ')} ${t.side.padEnd(5)} entry=${t.entry.toFixed(2)} exit=${t.exit.toFixed(2)} qty=${t.qty.toFixed(3)} ${sign}$${t.netPnl.toFixed(2)} ${t.reason} ${t.durMin}m`,
    );
  }
}

(async () => {
  console.log('Fetching BingX klines...');
  const creds = await getCreds();

  const m5 = await fetchKlines(creds, '5m', 8500);
  console.log(`Got ${m5.length} M5 candles (${new Date(m5[0].time).toISOString()} → ${new Date(m5[m5.length - 1].time).toISOString()})`);

  const h1 = await fetchKlines(creds, '1h', 800);
  console.log(`Got ${h1.length} 1h candles`);

  const htfTrend = buildHtfTrend(h1);

  console.log('\nRunning backtest...');
  const result = runBacktest(m5, htfTrend);
  printStats(result);

  const fs = require('fs');
  fs.writeFileSync('./bt_trades.json', JSON.stringify(result.trades, null, 2));
  console.log(`\nFull trade log written to ./bt_trades.json (${result.trades.length} trades)`);
})().catch((e) => {
  console.error('FAIL:', e.message);
  console.error(e.stack);
  process.exit(1);
});
