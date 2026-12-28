function isJPY(symbol) {
  return symbol.includes('JPY');
}

function calcPips(symbol, direction, entryPrice, exitPrice) {
  const mult = isJPY(symbol) ? 100 : 10000;
  if (direction === 'long') {
    return (exitPrice - entryPrice) * mult;
  } else {
    return (entryPrice - exitPrice) * mult;
  }
}

function calcEUR(symbol, pips, volume, usdjpyRate, eurusdRate) {
  if (isJPY(symbol)) {
    return pips * volume * 0.01 / usdjpyRate / eurusdRate;
  } else {
    return pips * volume * 0.0001 / eurusdRate;
  }
}

function determineReason(direction, exitPrice, stopLoss, takeProfit) {
  if (!stopLoss && !takeProfit) return 'Manual';

  const slDist = stopLoss ? Math.abs(exitPrice - stopLoss) : Infinity;
  const tpDist = takeProfit ? Math.abs(exitPrice - takeProfit) : Infinity;

  if (tpDist < slDist) {
    return 'TP ✅';
  } else {
    return 'SL ❌';
  }
}

function positionProgress(p, prices) {
  const mid = prices[p.symbol];
  const usdjpy = prices.USDJPY;
  const eurusd = prices.EURUSD;
  if (!mid || !eurusd || (isJPY(p.symbol) && !usdjpy)) {
    throw new Error('Missing quote or conversion rate');
  }
  const entry = parseFloat(p.entry_price);
  const tp = parseFloat(p.take_profit);
  const vol = parseFloat(p.volume);
  const jpy = isJPY(p.symbol);
  const pm = jpy ? 100 : 10000;

  let pips, progress;
  if (p.direction === 'long') {
    pips = (mid - entry) * pm;
    progress = tp ? (mid - entry) / Math.abs(tp - entry) * 100 : 0;
  } else {
    pips = (entry - mid) * pm;
    progress = tp ? (entry - mid) / Math.abs(entry - tp) * 100 : 0;
  }

  let eur;
  if (jpy) {
    eur = pips * vol * 0.01 / usdjpy / eurusd;
  } else {
    eur = pips * vol * 0.0001 / eurusd;
  }
  return { pips, progress, eur };
}

module.exports = { calcPips, calcEUR, determineReason, positionProgress };
