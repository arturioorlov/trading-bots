const { Pool } = require('pg');
const { createCanvas } = require('canvas');
const https = require('https');
function required(key) {
  const value = process.env[key];
  if (!value) throw new Error('Missing ' + key);
  return value;
}

const TG_TOKEN = process.env.TELEGRAM_BOT_TOKEN;
const CHAT_ID = process.env.TELEGRAM_CHAT_ID;
if (!TG_TOKEN || !CHAT_ID) throw new Error('Set the Telegram environment variables first');
const POLL_INTERVAL = 5000;

const goldbotPool = new Pool({
  connectionString: required('GOLDBOT_DATABASE_URL'), max: 3,

});
const petyabotPool = new Pool({
  connectionString: required('PETYABOT_DATABASE_URL'), max: 3,

});


const vasjabotPool = new Pool({
  connectionString: required('VASJABOT_DATABASE_URL'), max: 3,

});
vasjabotPool.on('connect', (client) => {
  client.query("SET search_path TO vasja, public").catch(() => {});
});

const efimbotPool = new Pool({
  connectionString: required('EFIMBOT_DATABASE_URL'), max: 3,

});
efimbotPool.on('connect', (client) => {
  client.query("SET search_path TO efim, public").catch(() => {});
});

let lastGoldbotTrades = new Map();
let lastPetyabotTrades = new Map();
let lastVasjabotTrades = new Map();
let lastEfimbotTrades = new Map();
let goldbotMaxId = 0;
let petyabotMaxId = 0;
let vasjabotMaxId = 0;
let efimbotMaxId = 0;
let initialized = false;
let dailyReportSent = '';

async function getCurrentPrice(pool, bot) {
  try {
    const q = bot === 'goldbot'
      ? 'SELECT mid FROM ticks ORDER BY tick_time DESC LIMIT 1'
      : 'SELECT mid FROM ticks ORDER BY ts DESC LIMIT 1';
    const r = await pool.query(q);
    return r.rows[0]?.mid ? parseFloat(r.rows[0].mid) : null;
  } catch (e) { return null; }
}

function calcLivePnl(trade, bot, currentPrice) {
  if (!currentPrice) return parseFloat(trade.pnl) || 0;
  const entry = parseFloat(trade.entry_price);
  const qty = bot === 'goldbot' ? (parseFloat(trade.amount) || 0) : (parseFloat(trade.quantity) || 0);
  const existing = parseFloat(trade.pnl) || 0;
  const isLong = trade.direction === 'Buy' || trade.position_side === 'LONG';
  const delta = (isLong ? (currentPrice - entry) : (entry - currentPrice)) * qty;
  return existing + delta;
}


const tradeMessageIds = new Map();

function sendMessage(text, replyTo) {
  return new Promise((resolve, reject) => {
    const payload = { chat_id: CHAT_ID, text, parse_mode: 'HTML', disable_web_page_preview: true };
    if (replyTo) {
      payload.reply_parameters = { message_id: replyTo, allow_sending_without_reply: true };
    }
    const body = JSON.stringify(payload);
    const req = https.request({
      hostname: 'api.telegram.org', path: `/bot${TG_TOKEN}/sendMessage`,
      method: 'POST', headers: { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(body) },
    }, res => { let d = ''; res.on('data', c => d += c); res.on('end', () => { try { resolve(JSON.parse(d)); } catch(e) { resolve({}); } }); });
    req.on('error', reject);
    req.write(body); req.end();
  });
}

function sendPhoto(pngBuffer, caption, replyTo) {
  return new Promise((resolve, reject) => {
    const boundary = '----FormBound' + Date.now();
    const fieldParts = [];
    fieldParts.push(Buffer.from(`--${boundary}\r\nContent-Disposition: form-data; name="chat_id"\r\n\r\n${CHAT_ID}\r\n`));
    fieldParts.push(Buffer.from(`--${boundary}\r\nContent-Disposition: form-data; name="parse_mode"\r\n\r\nHTML\r\n`));
    fieldParts.push(Buffer.from(`--${boundary}\r\nContent-Disposition: form-data; name="caption"\r\n\r\n${caption}\r\n`));
    if (replyTo) {
      const rp = JSON.stringify({ message_id: replyTo, allow_sending_without_reply: true });
      fieldParts.push(Buffer.from(`--${boundary}\r\nContent-Disposition: form-data; name="reply_parameters"\r\n\r\n${rp}\r\n`));
    }
    fieldParts.push(Buffer.from(`--${boundary}\r\nContent-Disposition: form-data; name="photo"; filename="chart.png"\r\nContent-Type: image/png\r\n\r\n`));
    const closing = Buffer.from(`\r\n--${boundary}--\r\n`);
    const body = Buffer.concat([...fieldParts, pngBuffer, closing]);
    const req = https.request({
      hostname: 'api.telegram.org', path: `/bot${TG_TOKEN}/sendPhoto`,
      method: 'POST', headers: { 'Content-Type': `multipart/form-data; boundary=${boundary}`, 'Content-Length': body.length },
    }, res => { let d = ''; res.on('data', c => d += c); res.on('end', () => { try { resolve(JSON.parse(d)); } catch(e) { resolve({}); } }); });
    req.on('error', reject);
    req.write(body); req.end();
  });
}

function drawMiniChart(candles, entryPrice, slPrice, tpPrices, direction) {
  const W = 800, H = 400;
  const canvas = createCanvas(W, H);
  const ctx = canvas.getContext('2d');

  const bg = ctx.createLinearGradient(0, 0, 0, H);
  bg.addColorStop(0, '#0f1419');
  bg.addColorStop(1, '#1a1f2e');
  ctx.fillStyle = bg;
  ctx.fillRect(0, 0, W, H);

  if (!candles || candles.length === 0) {
    ctx.fillStyle = '#6b7280'; ctx.font = '16px sans-serif';
    ctx.fillText('No candle data', W / 2 - 60, H / 2);
    return canvas.toBuffer('image/png');
  }

  const pad = { top: 30, right: 80, bottom: 40, left: 20 };
  const cw = (W - pad.left - pad.right) / candles.length;

  const allP = candles.flatMap(c => [parseFloat(c.high), parseFloat(c.low)]);
  if (entryPrice) allP.push(entryPrice);
  if (slPrice) allP.push(slPrice);
  if (tpPrices) tpPrices.filter(Boolean).forEach(p => allP.push(p));

  const minP = Math.min(...allP) * 0.9999;
  const maxP = Math.max(...allP) * 1.0001;
  const range = maxP - minP || 1;
  const y = p => pad.top + ((maxP - p) / range) * (H - pad.top - pad.bottom);

  ctx.strokeStyle = '#1f2937'; ctx.lineWidth = 0.5;
  for (let i = 0; i <= 4; i++) {
    const gy = pad.top + i * (H - pad.top - pad.bottom) / 4;
    ctx.beginPath(); ctx.moveTo(pad.left, gy); ctx.lineTo(W - pad.right, gy); ctx.stroke();
    ctx.fillStyle = '#4b5563'; ctx.font = '11px sans-serif';
    ctx.fillText((maxP - (i / 4) * range).toFixed(2), W - pad.right + 5, gy + 4);
  }

  candles.forEach((c, i) => {
    const x = pad.left + i * cw + cw / 2;
    const o = parseFloat(c.open), h = parseFloat(c.high), l = parseFloat(c.low), cl = parseFloat(c.close);
    const bull = cl >= o;
    const color = bull ? '#10b981' : '#ef4444';
    ctx.strokeStyle = color; ctx.lineWidth = 1;
    ctx.beginPath(); ctx.moveTo(x, y(h)); ctx.lineTo(x, y(l)); ctx.stroke();
    const bt = y(Math.max(o, cl)), bb = y(Math.min(o, cl));
    ctx.fillStyle = color;
    ctx.fillRect(x - cw * 0.35, bt, cw * 0.7, Math.max(bb - bt, 1));
  });

  if (entryPrice) {
    ctx.strokeStyle = '#3b82f6'; ctx.lineWidth = 2; ctx.setLineDash([8, 4]);
    ctx.beginPath(); ctx.moveTo(pad.left, y(entryPrice)); ctx.lineTo(W - pad.right, y(entryPrice)); ctx.stroke();
    ctx.setLineDash([]); ctx.fillStyle = '#3b82f6'; ctx.font = 'bold 12px sans-serif';
    ctx.fillText('ENTRY ' + entryPrice.toFixed(2), pad.left + 5, y(entryPrice) - 6);
  }

  if (slPrice) {
    ctx.strokeStyle = '#ef4444'; ctx.lineWidth = 1.5; ctx.setLineDash([4, 4]);
    ctx.beginPath(); ctx.moveTo(pad.left, y(slPrice)); ctx.lineTo(W - pad.right, y(slPrice)); ctx.stroke();
    ctx.setLineDash([]); ctx.fillStyle = '#ef4444'; ctx.font = '11px sans-serif';
    ctx.fillText('SL ' + slPrice.toFixed(2), pad.left + 5, y(slPrice) - 4);
  }

  const tpC = ['#10b981', '#06b6d4', '#8b5cf6'];
  (tpPrices || []).forEach((tp, i) => {
    if (!tp) return;
    ctx.strokeStyle = tpC[i]; ctx.lineWidth = 1; ctx.setLineDash([4, 4]);
    ctx.beginPath(); ctx.moveTo(pad.left, y(tp)); ctx.lineTo(W - pad.right, y(tp)); ctx.stroke();
    ctx.setLineDash([]); ctx.fillStyle = tpC[i]; ctx.font = '11px sans-serif';
    ctx.fillText('TP' + (i + 1) + ' ' + tp.toFixed(2), pad.left + 5, y(tp) - 4);
  });

  return canvas.toBuffer('image/png');
}

function drawPnlChart(dailyData) {
  const W = 800, H = 300;
  const canvas = createCanvas(W, H);
  const ctx = canvas.getContext('2d');
  const bg = ctx.createLinearGradient(0, 0, 0, H);
  bg.addColorStop(0, '#0f1419'); bg.addColorStop(1, '#1a1f2e');
  ctx.fillStyle = bg; ctx.fillRect(0, 0, W, H);

  if (!dailyData || dailyData.length === 0) return canvas.toBuffer('image/png');

  const pad = { top: 30, right: 60, bottom: 40, left: 60 };
  const plotW = W - pad.left - pad.right;
  const plotH = H - pad.top - pad.bottom;
  const values = dailyData.map(d => d.pnl);
  const maxV = Math.max(...values, 0);
  const minV = Math.min(...values, 0);
  const range = (maxV - minV) || 1;
  const barW = Math.max(plotW / values.length - 4, 8);
  const zeroY = pad.top + (maxV / range) * plotH;

  ctx.strokeStyle = '#374151'; ctx.lineWidth = 1;
  ctx.beginPath(); ctx.moveTo(pad.left, zeroY); ctx.lineTo(W - pad.right, zeroY); ctx.stroke();

  values.forEach((v, i) => {
    const x = pad.left + (i / values.length) * plotW + 2;
    const barH = Math.abs(v / range) * plotH;
    const barY = v >= 0 ? zeroY - barH : zeroY;
    ctx.fillStyle = v >= 0 ? '#10b981' : '#ef4444';
    ctx.fillRect(x, barY, barW, barH || 1);

    ctx.fillStyle = '#4b5563'; ctx.font = '9px sans-serif';
    const label = dailyData[i].date.substring(5);
    ctx.fillText(label, x, H - pad.bottom + 15);
  });

  ctx.fillStyle = '#6b7280'; ctx.font = '11px sans-serif';
  ctx.fillText('+' + maxV.toFixed(0), 5, pad.top + 10);
  ctx.fillText(minV.toFixed(0), 5, H - pad.bottom);

  ctx.fillStyle = '#9ca3af'; ctx.font = 'bold 14px sans-serif';
  ctx.fillText('Daily P&L (7 days)', W / 2 - 60, 18);

  return canvas.toBuffer('image/png');
}

function botLabel(bot) {
  if (bot === 'goldbot') return 'GoldBot';
  if (bot === 'vasjabot') return 'VasjaBot';
  if (bot === 'efimbot') return 'EfimBot';
  return 'PetyaBot';
}
function botSymbol(bot) {
  if (bot === 'goldbot') return 'XAU/USD';
  if (bot === 'vasjabot') return 'BTC-USDT';
  return 'XAUT-USDT';
}
function botSuffix(bot) {
  if (bot === 'vasjabot') return ' 20x';
  if (bot === 'efimbot') return ' 20x';
  return '';
}

function fmtOpen(trade, bot) {
  const bn = botLabel(bot) + botSuffix(bot);
  const sym = botSymbol(bot);
  const dir = (trade.direction === 'Buy' || trade.position_side === 'LONG') ? 'BUY (Long)' : 'SELL (Short)';
  const em = dir.startsWith('BUY') ? '\u{1F7E2}' : '\u{1F534}';

  let t = `${em} <b>TRADE OPENED \u2014 ${bn} #${trade.id}</b>\n\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\n`;
  t += `\u{1F4CA} <b>${sym}</b> | ${dir}\n`;
  t += `\u{1F4B0} Entry: <b>$${pf(trade.entry_price)}</b>\n`;
  if (trade.sl_price) t += `\u{1F6E1} SL: $${pf(trade.sl_price)}\n`;
  if (bot !== 'goldbot' && trade.tp1_price)
    t += `\u{1F3AF} TP1: $${pf(trade.tp1_price)} | TP2: $${pf(trade.tp2_price)} | TP3: $${pf(trade.tp3_price)}\n`;
  t += `\u{1F4D0} Strategy: <b>${trade.strategy}</b>`;
  const m = parseMeta(trade.metadata);
  if (m.atr) t += ` | ATR: ${parseFloat(m.atr).toFixed(2)}`;
  if (m.rsi) t += ` | RSI: ${parseFloat(m.rsi).toFixed(1)}`;
  t += '\n';
  const sz = trade.amount || trade.quantity;
  if (sz) t += `\u2696\uFE0F Size: ${parseFloat(sz)} ${bot === 'goldbot' ? 'oz' : 'units'}\n`;
  if (trade.opened_at) {
    const openTime = new Date(trade.opened_at).toISOString().replace('T', ' ').slice(0, 19);
    t += `\u{1F552} Opened: <code>${openTime} UTC</code>\n`;
  }
  return t;
}

function fmtClose(trade, bot) {
  const bn = botLabel(bot) + botSuffix(bot);
  const sym = botSymbol(bot);
  const pnl = parseFloat(trade.pnl) || 0;
  const em = pnl >= 0 ? '\u2705' : '\u274C';
  const dir = trade.direction || (trade.position_side === 'LONG' ? 'Buy' : 'Sell');

  let t = `${em} <b>TRADE CLOSED \u2014 ${bn} #${trade.id}</b>\n\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\n`;
  t += `\u{1F4CA} <b>${sym}</b> | ${dir} | <b>${trade.strategy}</b>\n`;
  t += `\u{1F4B0} Entry: $${pf(trade.entry_price)} \u2192 Exit: $${pf(trade.exit_price)}\n`;
  t += `\u{1F4B5} P&L: <b>${pnl >= 0 ? '+' : ''}${pnl.toFixed(2)}</b>\n`;
  if (trade.opened_at && trade.closed_at) {
    const dur = Math.round((new Date(trade.closed_at) - new Date(trade.opened_at)) / 60000);
    const openTime = new Date(trade.opened_at).toISOString().replace('T', ' ').slice(11, 16);
    const closeTime = new Date(trade.closed_at).toISOString().replace('T', ' ').slice(11, 16);
    t += `\u23F1 ${openTime} \u2192 ${closeTime} UTC (${dur >= 60 ? Math.floor(dur / 60) + 'h ' : ''}${dur % 60}m)\n`;
  }
  return t;
}

function fmtTP(trade, bot, stage, livePnl) {
  const bn = botLabel(bot) + botSuffix(bot);
  const sym = botSymbol(bot);
  const pnl = (typeof livePnl === 'number') ? livePnl : (parseFloat(trade.pnl) || 0);
  const pcts = { 1: '30%', 2: '30%', 3: '40%' };
  const dir = trade.direction || (trade.position_side === 'LONG' ? 'Buy' : 'Sell');

  let t = `\u{1F3AF} <b>TP${stage} HIT \u2014 ${bn} #${trade.id}</b>\n\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\n`;
  t += `\u{1F4CA} <b>${sym}</b> | ${dir} @ $${pf(trade.entry_price)}\n`;
  t += `\u{1F4B5} Unrealized P&L: <b>${pnl >= 0 ? '+' : ''}${pnl.toFixed(2)}</b>\n`;
  t += `\u{1F4E6} Closed: ${pcts[stage]} of position\n`;
  if (stage === 1) t += `\u{1F6E1} SL \u2192 Breakeven\n`;
  else if (stage === 2) t += `\u{1F6E1} SL \u2192 TP1 level\n`;
  return t;
}

function pf(v) { return v ? parseFloat(v).toFixed(2) : '---'; }
function parseMeta(m) { if (!m) return {}; return typeof m === 'string' ? JSON.parse(m) : m; }

async function getCandles(pool, bot, limit = 50) {
  try {
    if (bot === 'goldbot') {
      const r = await pool.query("SELECT open_price as open, high_price as high, low_price as low, close_price as close FROM candles WHERE timeframe='M5' ORDER BY candle_time DESC LIMIT $1", [limit]);
      return r.rows.reverse();
    } else {
      const r = await pool.query("SELECT open, high, low, close FROM candles ORDER BY ts DESC LIMIT $1", [limit]);
      return r.rows.reverse();
    }
  } catch (e) { return []; }
}

async function pollBot(pool, bot, lastTrades) {
  try {
    const q = bot === 'goldbot'
      ? "SELECT id, strategy, direction, entry_price, exit_price, amount, sl_price, tp_price, pnl, status, opened_at, closed_at, metadata FROM trades ORDER BY id"
      : "SELECT id, strategy, symbol, side, position_side, entry_price, exit_price, quantity, orig_quantity, sl_price, tp1_price, tp2_price, tp3_price, tp_stage, pnl, status, metadata, opened_at, closed_at FROM trades ORDER BY id";

    const { rows } = await pool.query(q);

    for (const trade of rows) {
      const id = trade.id;
      const prev = lastTrades.get(id);
      trade.entry_price = parseFloat(trade.entry_price);
      trade.exit_price = trade.exit_price ? parseFloat(trade.exit_price) : null;
      trade.sl_price = trade.sl_price ? parseFloat(trade.sl_price) : null;
      trade.pnl = trade.pnl ? parseFloat(trade.pnl) : null;
      if (bot !== 'goldbot') {
        trade.tp1_price = trade.tp1_price ? parseFloat(trade.tp1_price) : null;
        trade.tp2_price = trade.tp2_price ? parseFloat(trade.tp2_price) : null;
        trade.tp3_price = trade.tp3_price ? parseFloat(trade.tp3_price) : null;
        trade.quantity = trade.quantity ? parseFloat(trade.quantity) : null;
        trade.direction = trade.position_side === 'LONG' ? 'Buy' : 'Sell';
      } else {
        trade.amount = trade.amount ? parseFloat(trade.amount) : null;
      }
      const meta = parseMeta(trade.metadata);
      const tpStage = trade.tp_stage || meta.tp_stage || 0;

      const tradeKey = `${bot}-${id}`;

      if (!prev) {
        lastTrades.set(id, { status: trade.status, tp_stage: tpStage, pnl: trade.pnl });
        const currentMaxId = bot === 'goldbot' ? goldbotMaxId
          : bot === 'vasjabot' ? vasjabotMaxId
          : bot === 'efimbot' ? efimbotMaxId
          : petyabotMaxId;

        if (initialized && id > currentMaxId && trade.status === 'open') {
          const candles = await getCandles(pool, bot);
          const tps = bot === 'goldbot' ? [trade.tp_price ? parseFloat(trade.tp_price) : null] : [trade.tp1_price, trade.tp2_price, trade.tp3_price];
          const chart = drawMiniChart(candles, trade.entry_price, trade.sl_price, tps, trade.direction);
          const resp = await sendPhoto(chart, fmtOpen(trade, bot));
          if (resp?.ok && resp.result?.message_id) {
            tradeMessageIds.set(tradeKey, resp.result.message_id);
          }
          console.log(`[${bot}] TRADE OPENED #${id} (new) msgId=${resp?.result?.message_id}`);
        }
        if (bot === 'goldbot') goldbotMaxId = Math.max(goldbotMaxId, id);
        else if (bot === 'vasjabot') vasjabotMaxId = Math.max(vasjabotMaxId, id);
        else if (bot === 'efimbot') efimbotMaxId = Math.max(efimbotMaxId, id);
        else petyabotMaxId = Math.max(petyabotMaxId, id);
        continue;
      }

      if (prev.status !== 'open' && trade.status === 'open') {
        const candles = await getCandles(pool, bot);
        const tps = bot === 'goldbot' ? [trade.tp_price ? parseFloat(trade.tp_price) : null] : [trade.tp1_price, trade.tp2_price, trade.tp3_price];
        const chart = drawMiniChart(candles, trade.entry_price, trade.sl_price, tps, trade.direction);
        const resp = await sendPhoto(chart, fmtOpen(trade, bot));
        if (resp?.ok && resp.result?.message_id) {
          tradeMessageIds.set(tradeKey, resp.result.message_id);
        }
        console.log(`[${bot}] TRADE OPENED #${id} msgId=${resp?.result?.message_id}`);
      }

      if (prev.status === 'open' && trade.status === 'closed') {
        const replyTo = tradeMessageIds.get(tradeKey);
        await sendMessage(fmtClose(trade, bot), replyTo);
        tradeMessageIds.delete(tradeKey); // cleanup
        console.log(`[${bot}] TRADE CLOSED #${id} pnl=${trade.pnl} reply=${replyTo || 'none'}`);
      }

      if (tpStage > prev.tp_stage && trade.status === 'open') {
        const currentPrice = await getCurrentPrice(pool, bot);
        const livePnl = calcLivePnl(trade, bot, currentPrice);
        const replyTo = tradeMessageIds.get(tradeKey);
        await sendMessage(fmtTP(trade, bot, tpStage, livePnl), replyTo);
        console.log(`[${bot}] TP${tpStage} HIT #${id} livePnl=${livePnl.toFixed(2)} reply=${replyTo || 'none'}`);
      }

      lastTrades.set(id, { status: trade.status, tp_stage: tpStage, pnl: trade.pnl });
    }
  } catch (e) {
    console.error(`[${bot}] poll error:`, e.message);
  }
}

async function dailyReport() {
  const today = new Date().toISOString().split('T')[0];
  if (dailyReportSent === today) return;
  if (new Date().getUTCHours() !== 20) return;

  try {
    const dailyQ = "SELECT COUNT(*) as cnt, COALESCE(SUM(pnl),0) as total, COUNT(*) FILTER (WHERE pnl > 0) as wins FROM trades WHERE status='closed' AND closed_at::date = CURRENT_DATE";
    const seriesQ = "SELECT DATE(closed_at) as d, SUM(pnl) as p FROM trades WHERE status='closed' AND closed_at >= CURRENT_DATE - 7 GROUP BY 1 ORDER BY 1";

    const [gR, pR, vR, eR, dG, dP, dV, dE] = await Promise.all([
      goldbotPool.query(dailyQ),
      petyabotPool.query(dailyQ),
      vasjabotPool.query(dailyQ),
      efimbotPool.query(dailyQ),
      goldbotPool.query(seriesQ),
      petyabotPool.query(seriesQ),
      vasjabotPool.query(seriesQ),
      efimbotPool.query(seriesQ),
    ]);

    const g = gR.rows[0], p = pR.rows[0], v = vR.rows[0], e = eR.rows[0];
    const gPnl = parseFloat(g.total), pPnl = parseFloat(p.total), vPnl = parseFloat(v.total), ePnl = parseFloat(e.total);
    const totalPnl = gPnl + pPnl + vPnl + ePnl;
    const totalTrades = parseInt(g.cnt) + parseInt(p.cnt) + parseInt(v.cnt) + parseInt(e.cnt);
    const totalWins = parseInt(g.wins) + parseInt(p.wins) + parseInt(v.wins) + parseInt(e.wins);
    const wr = totalTrades > 0 ? ((totalWins / totalTrades) * 100).toFixed(0) : '0';

    const merged = new Map();
    for (const r of [...dG.rows, ...dP.rows, ...dV.rows, ...dE.rows]) {
      const d = r.d.toISOString().split('T')[0];
      merged.set(d, (merged.get(d) || 0) + parseFloat(r.p));
    }
    const dailyData = [...merged.entries()].sort().map(([d, pnl]) => ({ date: d, pnl }));
    const chart = drawPnlChart(dailyData);

    const em = totalPnl >= 0 ? '\u{1F4C8}' : '\u{1F4C9}';
    let t = `${em} <b>DAILY REPORT \u2014 ${today}</b>\n\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\n\n`;
    t += `\u{1F4B5} Total P&L: <b>${totalPnl >= 0 ? '+' : ''}${totalPnl.toFixed(2)}</b>\n`;
    t += `\u{1F4CA} Trades: ${totalTrades} | Win: ${wr}%\n\n`;
    if (parseInt(g.cnt) > 0) t += `\u{1F947} GoldBot: ${g.cnt} trades, ${gPnl >= 0 ? '+' : ''}${gPnl.toFixed(2)}\n`;
    if (parseInt(p.cnt) > 0) t += `\u{1F948} PetyaBot: ${p.cnt} trades, ${pPnl >= 0 ? '+' : ''}${pPnl.toFixed(2)}\n`;
    if (parseInt(v.cnt) > 0) t += `\u{1F949} VasjaBot BTC 20x: ${v.cnt} trades, ${vPnl >= 0 ? '+' : ''}${vPnl.toFixed(2)}\n`;
    if (parseInt(e.cnt) > 0) t += `\u{1F396}\u{FE0F} EfimBot 20x: ${e.cnt} trades, ${ePnl >= 0 ? '+' : ''}${ePnl.toFixed(2)}\n`;
    if (totalTrades === 0) t += 'No trades today \u{1F634}\n';

    await sendPhoto(chart, t);
    dailyReportSent = today;
    console.log('Daily report sent');
  } catch (e) { console.error('daily report error:', e.message); }
}

const alertCooldowns = new Map(); // key -> lastSentTimestamp
const COOLDOWN_MS = 30 * 60 * 1000; // 30 min

function canAlert(key) {
  const last = alertCooldowns.get(key) || 0;
  if (Date.now() - last < COOLDOWN_MS) return false;
  alertCooldowns.set(key, Date.now());
  return true;
}

function isGoldbotMarketHours() {
  const now = new Date();
  const day = now.getUTCDay(); // 0=Sun, 6=Sat
  const hour = now.getUTCHours();

  if (day === 0 || day === 6) return false;
  if (day === 5 && hour >= 21) return false;
  return true;
}

async function healthCheck() {

  for (const [pool, bot] of [[goldbotPool, 'goldbot'], [petyabotPool, 'petyabot'], [vasjabotPool, 'vasjabot'], [efimbotPool, 'efimbot']]) {
    try {

      const stateRes = await pool.query("SELECT value FROM bot_state WHERE key='status'");
      const status = stateRes.rows[0]?.value;
      if (status && status !== 'running' && canAlert(`${bot}-down`)) {
        await sendMessage(`\u{1F6A8} <b>BOT DOWN \u2014 ${botLabel(bot)}${botSuffix(bot)}</b>\n\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\nStatus: <code>${status}</code>\nCheck immediately!`);
        console.log(`[health] ${bot} status: ${status} - ALERT SENT`);
      }

      const tickCol = bot === 'goldbot' ? 'tick_time' : 'ts';
      const tickRes = await pool.query(`SELECT MAX(${tickCol}) as last_tick FROM ticks`);
      const lastTick = tickRes.rows[0]?.last_tick;
      if (lastTick) {
        const staleMinutes = (Date.now() - new Date(lastTick).getTime()) / 60000;
        const shouldBeActive = bot !== 'goldbot' || isGoldbotMarketHours();
        if (shouldBeActive && staleMinutes > 5 && canAlert(`${bot}-stale`)) {
          await sendMessage(`\u{26A0}\u{FE0F} <b>NO DATA \u2014 ${botLabel(bot)}${botSuffix(bot)}</b>\n\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\nLast tick: ${Math.round(staleMinutes)}m ago\nBot may be disconnected from exchange.`);
          console.log(`[health] ${bot} stale: ${Math.round(staleMinutes)}m`);
        }
      }

      const pnlRes = await pool.query("SELECT COALESCE(SUM(pnl), 0) as daily_pnl FROM trades WHERE status='closed' AND closed_at::date = CURRENT_DATE");
      const dailyPnl = parseFloat(pnlRes.rows[0]?.daily_pnl) || 0;
      if (dailyPnl < -100 && canAlert(`${bot}-loss`)) {
        await sendMessage(`\u{1F4C9} <b>HIGH LOSS \u2014 ${botLabel(bot)}${botSuffix(bot)}</b>\n\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\nDaily P&L: <b>${dailyPnl.toFixed(2)}</b>\nApproaching daily loss limit!`);
        console.log(`[health] ${bot} daily loss: ${dailyPnl}`);
      }
    } catch (e) {
      if (canAlert(`${bot}-db-error`)) {
        await sendMessage(`\u{1F525} <b>DB ERROR \u2014 ${botLabel(bot)}${botSuffix(bot)}</b>\n\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\u2501\n<code>${e.message}</code>`);
      }
    }
  }

}

async function main() {
  console.log('Trading Alerts v4 starting (4 bots: gold/petya/vasja/efim)...');

  await pollBot(goldbotPool, 'goldbot', lastGoldbotTrades);
  await pollBot(petyabotPool, 'petyabot', lastPetyabotTrades);
  await pollBot(vasjabotPool, 'vasjabot', lastVasjabotTrades);
  await pollBot(efimbotPool, 'efimbot', lastEfimbotTrades);
  initialized = true;
  console.log(`Loaded: ${lastGoldbotTrades.size} goldbot (maxId=${goldbotMaxId}), ${lastPetyabotTrades.size} petyabot (maxId=${petyabotMaxId}), ${lastVasjabotTrades.size} vasjabot (maxId=${vasjabotMaxId}), ${lastEfimbotTrades.size} efimbot (maxId=${efimbotMaxId})`);

  await sendMessage('\u{1F916} <b>Trading Alerts v4 started</b>\nMonitoring 4 bots: GoldBot, PetyaBot, VasjaBot BTC 20x, EfimBot 20x');

  setInterval(async () => {
    await pollBot(goldbotPool, 'goldbot', lastGoldbotTrades);
    await pollBot(petyabotPool, 'petyabot', lastPetyabotTrades);
    await pollBot(vasjabotPool, 'vasjabot', lastVasjabotTrades);
    await pollBot(efimbotPool, 'efimbot', lastEfimbotTrades);
  }, POLL_INTERVAL);

  setInterval(healthCheck, 60000);

  setInterval(dailyReport, 60000);

  console.log('Polling trades every 5s, health every 60s');
}

main().catch(e => { console.error('FATAL:', e); process.exit(1); });
