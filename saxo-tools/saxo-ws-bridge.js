const parseMessage = require('./parse-message');
const WebSocket = require('ws');
const https = require('https');
const { required, database } = require('./settings');
const pool = database();
const CONFIG = {
  wsEndpoint: 'wss://sim-streaming.saxobank.com/sim/oapi/streaming/ws/connect',
  restEndpoint: 'https://gateway.saxobank.com/sim/openapi',
  reconnectDelayMs: 5000,
  maxReconnectAttempts: 10,
  heartbeatIntervalMs: 30000,
  clientKey: required('SAXO_CLIENT_KEY'),
  accountKey: required('SAXO_ACCOUNT_KEY'),
};

let ws = null;
let reconnectAttempts = 0;
let contextId = null;
let lastMessageId = null;
let heartbeatTimer = null;
let tickCheckTimer = null;
let disconnectTime = null; // Track when we disconnect for gap detection

let tickCount = 0;
let lastTickTime = Date.now();

const trackedPositions = new Map();
const trackedOrders = new Map();
const recentlyClosed = new Set();

function generateContextId() {
  return `fx-${Date.now().toString(36)}`;
}

function getAccessToken() {
  return required('SAXO_ACCESS_TOKEN');
}

function logEvent(type) {
  console.log('[EVENT]', type);
}

async function recordPositionClose(position, closeReason, finalPnl) {
  const closeData = {
    timestamp: new Date().toISOString(),
    positionId: position.id,
    symbol: position.symbol,
    direction: position.direction,
    entryPrice: position.entryPrice,
    exitPrice: position.currentPrice,
    pnl: finalPnl,
    pnlBaseCurrency: position.pnlBaseCurrency,
    closeReason, // 'sl_hit', 'tp_hit', 'manual', 'unknown'
    durationMs: Date.now() - position.openedAt,
  };
  try {
    const findResult = await pool.query(
      `SELECT id, symbol, direction, entry_price, stop_loss, take_profit
       FROM fx_positions
       WHERE saxo_position_id = $1 AND status = 'open'
       LIMIT 1`,
      [position.id]
    );

    if (findResult.rows.length > 0) {
      const dbPos = findResult.rows[0];
      const dbPositionId = dbPos.id;

      await pool.query(
        `UPDATE fx_positions
         SET status = 'closed',
             exit_price = $1,
             pnl = $2,
             closed_at = NOW()
         WHERE id = $3`,
        [position.currentPrice, finalPnl, dbPositionId]
      );

      await pool.query(
        `INSERT INTO fx_decisions
         (position_id, decision_type, reasoning, market_context, confidence)
         VALUES ($1, 'close', $2, $3, 0)`,
        [
          dbPositionId,
          `Position closed: ${closeReason}. Awaiting AI analysis.`,
          JSON.stringify({
            closeReason,
            finalPnl,
            exitPrice: position.currentPrice,
            entryPrice: dbPos.entry_price,
            stopLoss: dbPos.stop_loss,
            takeProfit: dbPos.take_profit,
            saxoPositionId: position.id,
            needsAnalysis: true,
          }),
        ]
      );

    } else {
      const fallbackResult = await pool.query(
        `SELECT id FROM fx_positions
         WHERE symbol = $1 AND direction = $2 AND status = 'open'
         ORDER BY opened_at DESC LIMIT 1`,
        [position.symbol, position.direction]
      );

      if (fallbackResult.rows.length > 0) {
        const dbPositionId = fallbackResult.rows[0].id;

        await pool.query(
          `UPDATE fx_positions
           SET status = 'closed', exit_price = $1, pnl = $2, closed_at = NOW(), saxo_position_id = $3
           WHERE id = $4`,
          [position.currentPrice, finalPnl, position.id, dbPositionId]
        );

        await pool.query(
          `INSERT INTO fx_decisions
           (position_id, decision_type, reasoning, market_context)
           VALUES ($1, 'close', $2, $3)`,
          [
            dbPositionId,
            `Position closed: ${closeReason}. Awaiting AI analysis.`,
            JSON.stringify({ closeReason, finalPnl, exitPrice: position.currentPrice, saxoPositionId: position.id, needsAnalysis: true }),
          ]
        );

      }
    }
  } catch (err) {
    console.error('[DB] Error recording close:', err.message);
  }

  logEvent('position_closed', closeData);
}

function processPositionUpdate(positions) {
  for (const pos of positions) {
    const posId = pos.PositionId;
    const view = pos.PositionView || pos;
    const base = pos.PositionBase || {};

    if (base.Amount === 0 || pos.__removed) {
      if (trackedPositions.has(posId) && !recentlyClosed.has(posId)) {
        const tracked = trackedPositions.get(posId);

        handlePositionClose(posId, 'stream_closed');
      }
      continue;
    }

    if (!trackedPositions.has(posId)) {
      const symbol = base.Uic ? getSymbolFromUic(base.Uic) : (base.Symbol || 'UNKNOWN');
      const tracked = {
        id: posId,
        symbol: symbol,
        uic: base.Uic,
        direction: (base.Amount || 0) > 0 ? 'long' : 'short',
        entryPrice: view.AverageOpenPrice || base.OpenPrice || 0,
        volume: Math.abs(base.Amount || 0),
        pnl: view.ProfitLossOnTrade || 0,
        pnlBaseCurrency: view.ProfitLossOnTradeInBaseCurrency || 0,
        currentPrice: view.CurrentPrice || 0,
        lastUpdate: Date.now(),
        openedAt: Date.now(),

      };

      trackedPositions.set(posId, tracked);

      logEvent('position_opened', tracked);
    } else {
      const tracked = trackedPositions.get(posId);
      if (view.ProfitLossOnTrade !== undefined) tracked.pnl = view.ProfitLossOnTrade;
      if (view.ProfitLossOnTradeInBaseCurrency !== undefined) tracked.pnlBaseCurrency = view.ProfitLossOnTradeInBaseCurrency;
      if (view.CurrentPrice !== undefined) tracked.currentPrice = view.CurrentPrice;
      if (view.AverageOpenPrice !== undefined) tracked.entryPrice = view.AverageOpenPrice;
      tracked.lastUpdate = Date.now();

    }
  }
}

let uicSymbolMap = {};

async function loadUicMapping() {
  try {
    const result = await pool.query('SELECT uic, symbol FROM fx_instruments');
    for (const row of result.rows) {
      uicSymbolMap[row.uic] = row.symbol;
    }
    console.log(`[DB] Loaded ${result.rows.length} UIC->Symbol mappings`);
  } catch (err) {
    console.error('[DB] Failed to load UIC mapping:', err.message);
    uicSymbolMap = {
      21: 'EURUSD', 42: 'USDJPY', 31: 'GBPUSD', 4: 'AUDUSD', 38: 'USDCAD',
      39: 'USDCHF', 37: 'NZDUSD', 18: 'EURJPY', 26: 'GBPJPY', 2: 'AUDJPY',
      17: 'EURGBP', 12: 'EURAUD', 14: 'EURCHF', 13: 'EURCAD', 22: 'GBPAUD',
      23: 'GBPCAD', 24: 'GBPCHF', 28: 'GBPNZD', 3: 'AUDNZD', 1: 'AUDCAD',
      5027: 'AUDCHF', 36: 'NZDJPY', 33: 'NZDCAD', 34: 'NZDCHF', 6: 'CADJPY',
      5: 'CADCHF', 8: 'CHFJPY',
    };
  }
}

function getSymbolFromUic(uic) {
  return uicSymbolMap[uic] || `UIC_${uic}`;
}

function isMarketOpen() {
  const now = new Date();
  const day = now.getUTCDay();
  const hour = now.getUTCHours();
  if (day === 6) return false; // Saturday
  if (day === 5 && hour >= 21) return false; // Friday evening
  if (day === 0 && hour < 21) return false; // Sunday before open
  return true;
}

async function insertTick(symbol, uic, bid, ask, tickTime) {
  try {
    await pool.query(
      `INSERT INTO fx_ticks (symbol, uic, bid, ask, tick_time) VALUES ($1, $2, $3, $4, $5)`,
      [symbol, uic, bid, ask, tickTime]
    );
    tickCount++;
    lastTickTime = Date.now();
  } catch (err) {
    console.error('[TICK] Insert error:', err.message);
  }
}

async function upsertM1Candle(symbol, bid, tickTime) {
  const candleTime = new Date(tickTime);
  candleTime.setUTCSeconds(0, 0);

  try {
    await pool.query(
      `INSERT INTO fx_candles_m1 (symbol, candle_time, open_price, high_price, low_price, close_price, tick_count)
       VALUES ($1, $2, $3, $3, $3, $3, 1)
       ON CONFLICT (symbol, candle_time) DO UPDATE SET
         high_price = GREATEST(fx_candles_m1.high_price, $3),
         low_price = LEAST(fx_candles_m1.low_price, $3),
         close_price = $3,
         tick_count = fx_candles_m1.tick_count + 1`,
      [symbol, candleTime, bid]
    );
  } catch (err) {
    console.error('[CANDLE] Upsert error:', err.message);
  }
}

function processPriceUpdate(refId, data) {
  const quotes = Array.isArray(data) ? data : [data];
  for (const q of quotes) {
    const uic = q.Uic || parseInt(refId.replace('price_', ''));
    const symbol = getSymbolFromUic(uic);
    const bid = q.Bid || q.Quote?.Bid;
    const ask = q.Ask || q.Quote?.Ask;
    if (!bid || !ask) continue;

    const tickTime = q.LastUpdated ? new Date(q.LastUpdated) : new Date();
    insertTick(symbol, uic, bid, ask, tickTime);
    upsertM1Candle(symbol, bid, tickTime);
  }
}

async function subscribePrices(token) {
  const uics = Object.keys(uicSymbolMap).map(Number);
  console.log(`[PRICES] Subscribing to ${uics.length} instruments...`);

  let success = 0;
  for (const uic of uics) {
    try {
      const url = new URL(CONFIG.restEndpoint + '/trade/v1/prices/subscriptions');
      const body = JSON.stringify({
        ContextId: contextId,
        ReferenceId: `price_${uic}`,
        Arguments: { Uic: uic, AssetType: 'FxSpot' },
        RefreshRate: 1000,
      });

      await new Promise((resolve, reject) => {
        const req = https.request(url, {
          method: 'POST',
          headers: {
            'Authorization': `Bearer ${token}`,
            'Content-Type': 'application/json',
            'Content-Length': Buffer.byteLength(body),
          },
        }, (res) => {
          let data = '';
          res.on('data', chunk => data += chunk);
          res.on('end', () => {
            if (res.statusCode === 201) {
              success++;
              try {
                const resp = JSON.parse(data);
                if (resp.Snapshot) {
                  processPriceUpdate(`price_${uic}`, resp.Snapshot);
                }
              } catch (e) {}
              resolve();
            } else {
              console.error(`[PRICES] Sub failed for UIC ${uic}: ${res.statusCode}`);
              resolve(); // Don't reject, continue with others
            }
          });
        });
        req.on('error', (e) => { console.error(`[PRICES] Error UIC ${uic}:`, e.message); resolve(); });
        req.write(body);
        req.end();
      });

      await new Promise(r => setTimeout(r, 200));
    } catch (err) {
      console.error(`[PRICES] Sub error UIC ${uic}:`, err.message);
    }
  }
  console.log(`[PRICES] ${success}/${uics.length} subscriptions active`);
}

function startTickHealthCheck() {
  tickCheckTimer = setInterval(() => {
    if (!isMarketOpen()) return;
    const elapsed = Date.now() - lastTickTime;
    if (elapsed > 60000) {
      console.warn(`[TICK WARNING] No ticks for ${Math.round(elapsed / 1000)}s during market hours!`);
      logEvent('tick_stale', { silenceMs: elapsed });
    }
  }, 30000);
}

async function recordDataGap(reason) {
  if (!disconnectTime) return;
  const gapDuration = Date.now() - disconnectTime;
  if (gapDuration < 120000) return; // < 2 min, ignore

  try {
    await pool.query(
      `INSERT INTO fx_data_gaps (start_time, end_time, reason) VALUES ($1, $2, $3)`,
      [new Date(disconnectTime), new Date(), reason]
    );
    console.log(`[GAP] Recorded data gap: ${Math.round(gapDuration / 1000)}s (${reason})`);
  } catch (err) {
    console.error('[GAP] Error recording:', err.message);
  }
}

async function handlePositionClose(posId, reason) {
  if (recentlyClosed.has(posId)) return;

  const pos = trackedPositions.get(posId);
  if (!pos) return;

  recentlyClosed.add(posId);
  await recordPositionClose(pos, reason, pos.pnlBaseCurrency || 0);
  trackedPositions.delete(posId);

  setTimeout(() => recentlyClosed.delete(posId), 300000);
}

function processOrderUpdate(orders) {
  for (const order of orders) {
    const orderId = order.OrderId;
    const status = order.Status;
    const orderType = order.OrderType; // 'Stop', 'Limit', 'Market'
    const buySell = order.BuySell;
    const uic = order.Uic;

    if (!trackedOrders.has(orderId)) {
      trackedOrders.set(orderId, {
        id: orderId,
        type: orderType,
        buySell: buySell,
        uic: uic,
        price: order.Price,
        status: status,
        distanceToMarket: order.DistanceToMarket,
        filledPrice: null,
      });
    }

    const tracked = trackedOrders.get(orderId);
    const prevStatus = tracked.status;
    tracked.status = status;
    tracked.distanceToMarket = order.DistanceToMarket;

    if (prevStatus !== 'Filled' && status === 'Filled') {
      const fillType = orderType === 'Stop' ? 'sl_hit' : orderType === 'Limit' ? 'tp_hit' : 'manual_close';
      tracked.filledPrice = order.FilledPrice || order.CurrentPrice;

      logEvent('order_filled', {
        orderId,
        type: orderType,
        buySell,
        uic,
        fillType,
        filledPrice: tracked.filledPrice,
        symbol: getSymbolFromUic(uic),
      });

      const symbol = getSymbolFromUic(uic);
      for (const [posId, pos] of trackedPositions) {
        const posMatchesOrder = pos.uic === uic || pos.symbol === symbol;
        if (posMatchesOrder && !recentlyClosed.has(posId)) {
          handlePositionClose(posId, fillType);
          break;
        }
      }
    }

  }
}
async function createSubscription(token, type, args) {
  const endpoints = {
    positions: '/port/v1/positions/subscriptions',
    orders: '/port/v1/orders/subscriptions',
  };

  const url = new URL(CONFIG.restEndpoint + endpoints[type]);

  return new Promise((resolve, reject) => {
    const data = JSON.stringify({
      ContextId: contextId,
      ReferenceId: `${type}_${Date.now()}`,
      Arguments: args,
      RefreshRate: 1000,
    });

    const req = https.request(url, {
      method: 'POST',
      headers: {
        'Authorization': `Bearer ${token}`,
        'Content-Type': 'application/json',
        'Content-Length': Buffer.byteLength(data),
      },
    }, (res) => {
      let body = '';
      res.on('data', chunk => body += chunk);
      res.on('end', () => {
        if (res.statusCode === 201) {
          console.log(`[SUB] ${type} subscription created`);
          try {
            const response = JSON.parse(body);
            if (response.Snapshot && response.Snapshot.Data) {
              console.log(`[SUB] ${type} initial snapshot: ${response.Snapshot.Data.length} items`);
              if (type === 'positions') {
                processPositionUpdate(response.Snapshot.Data);
              }
            }
            resolve(response);
          } catch (e) {
            resolve({});
          }
        } else {
          reject(new Error(`Subscription failed: ${res.statusCode}`));
        }
      });
    });
    req.on('error', reject);
    req.write(data);
    req.end();
  });
}

async function connect() {
  try {
    const token = await getAccessToken();
    contextId = generateContextId();

    let wsUrl = `${CONFIG.wsEndpoint}?contextId=${contextId}`;
    if (lastMessageId) {
      wsUrl += `&messageid=${lastMessageId}`;
    }

    console.log(`[WS] Connecting`);

    ws = new WebSocket(wsUrl, {
      headers: { 'Authorization': `Bearer ${token}` },
    });

    ws.on('open', async () => {
      console.log('[WS] Connected!');
      reconnectAttempts = 0;

      if (disconnectTime) {
        await recordDataGap('ws_reconnect');
        disconnectTime = null;
      }

      try {
        await createSubscription(token, 'positions', {
          ClientKey: CONFIG.clientKey,
          AccountKey: CONFIG.accountKey,
        });

        await createSubscription(token, 'orders', {
          ClientKey: CONFIG.clientKey,
          AccountKey: CONFIG.accountKey,
        });

        await subscribePrices(token);

        console.log('[WS] Subscription requests completed');
      } catch (e) {
        console.error('[SUB] Failed:', e.message);
      }

      heartbeatTimer = setInterval(() => {
        if (ws && ws.readyState === WebSocket.OPEN) {
          ws.ping();
        }
      }, CONFIG.heartbeatIntervalMs);

      startTickHealthCheck();

    });

    ws.on('message', async (data) => {
      const messages = parseMessage(data);

      for (const msg of messages) {
        lastMessageId = msg.messageId;

        if (msg.refId.startsWith('_')) {
          if (msg.refId === '_resetsubscriptions') {
            console.log('[CTRL] Reset required, reconnecting...');
            ws.close();
          }
          continue;
        }

        const refType = msg.refId.split('_')[0];
        if (refType === 'positions' && Array.isArray(msg.payload)) {
          processPositionUpdate(msg.payload);
        } else if (refType === 'orders' && Array.isArray(msg.payload)) {
          processOrderUpdate(msg.payload);
        } else if (refType === 'price') {
          processPriceUpdate(msg.refId, msg.payload);
        }
      }
    });

    ws.on('close', (code, reason) => {
      disconnectTime = disconnectTime || Date.now();
      clearInterval(heartbeatTimer);
      clearInterval(tickCheckTimer);
      scheduleReconnect();
    });

    ws.on('error', (err) => {
      console.error('[WS] Error:', err.message);
    });

    ws.on('pong', () => {
      console.log('[WS] Pong received');
    });

  } catch (err) {
    console.error('[WS] Connect failed:', err.message);
    scheduleReconnect();
  }
}

function scheduleReconnect() {
  if (reconnectAttempts >= CONFIG.maxReconnectAttempts) {
    console.error('[WS] Max reconnect attempts reached, exiting');
    process.exit(1);
  }

  reconnectAttempts++;
  const delay = CONFIG.reconnectDelayMs * Math.min(reconnectAttempts, 5);

  setTimeout(connect, delay);
}

process.on('SIGINT', () => {
  console.log('[WS] Shutting down...');
  if (ws) ws.close();
  pool.end();
  process.exit(0);
});

process.on('SIGTERM', () => {
  console.log('[WS] Terminated');
  if (ws) ws.close();
  pool.end();
  process.exit(0);
});

async function main() {
  await loadUicMapping();
  connect();
}

main().catch(err => {
  console.error('[FATAL] Bridge stopped');
  process.exit(1);
});
