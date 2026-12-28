const https = require('https');
const { required, database } = require('./settings');
const pool = database();

const ACCOUNT_KEY = required('SAXO_ACCOUNT_KEY');
const CLIENT_KEY = required('SAXO_CLIENT_KEY');

function getToken() {
  return required('SAXO_ACCESS_TOKEN');
}

const STAGES = [
  { pct: 0.30, closePct: 0.33, slMoveTo: 0.00, label: '30%' },  // SL → entry (breakeven)
  { pct: 0.60, closePct: 0.33, slMoveTo: 0.30, label: '60%' },  // SL → 30% TP level
  { pct: 0.90, closePct: 0.17, slMoveTo: 0.60, label: '90%' },  // SL → 60% TP level
];
function saxoGet(path, token) {
  return new Promise((resolve, reject) => {
    https.get({
      hostname: 'gateway.saxobank.com',
      path: '/sim/openapi' + path,
      headers: { 'Authorization': 'Bearer ' + token }
    }, res => {
      let data = '';
      res.on('data', d => data += d);
      res.on('end', () => {
        try { resolve({ status: res.statusCode, body: JSON.parse(data) }); }
        catch(e) { resolve({ status: res.statusCode, body: data }); }
      });
    }).on('error', reject);
  });
}

function saxoPost(path, token, payload) {
  return new Promise((resolve, reject) => {
    const postData = JSON.stringify(payload);
    const req = https.request({
      hostname: 'gateway.saxobank.com',
      path: '/sim/openapi' + path,
      method: 'POST',
      headers: {
        'Authorization': 'Bearer ' + token,
        'Content-Type': 'application/json',
        'Content-Length': Buffer.byteLength(postData)
      }
    }, res => {
      let data = '';
      res.on('data', d => data += d);
      res.on('end', () => {
        try { resolve({ status: res.statusCode, body: JSON.parse(data) }); }
        catch(e) { resolve({ status: res.statusCode, body: data }); }
      });
    });
    req.on('error', reject);
    req.write(postData);
    req.end();
  });
}

function saxoDelete(path, token) {
  return new Promise((resolve, reject) => {
    const req = https.request({
      hostname: 'gateway.saxobank.com',
      path: '/sim/openapi' + path,
      method: 'DELETE',
      headers: { 'Authorization': 'Bearer ' + token }
    }, res => {
      let data = '';
      res.on('data', d => data += d);
      res.on('end', () => {
        try { resolve({ status: res.statusCode, body: JSON.parse(data) }); }
        catch(e) { resolve({ status: res.statusCode, body: data || 'OK' }); }
      });
    });
    req.on('error', reject);
    req.end();
  });
}

async function moveSlOrder(token, oldOrderId, uic, buySell, newPrice, newAmount, symbol, stageLabel) {
  const delResult = await saxoDelete(
    `/trade/v2/orders/${oldOrderId}?AccountKey=${encodeURIComponent(ACCOUNT_KEY)}`,
    token
  );
  if (delResult.status !== 200) {
    console.error(`  ❌ Failed to delete old SL ${oldOrderId}: ${delResult.status}`);
    return false;
  }

  const newResult = await saxoPost('/trade/v2/orders', token, {
    AccountKey: ACCOUNT_KEY,
    Uic: uic,
    AssetType: 'FxSpot',
    BuySell: buySell,
    Amount: Math.max(1000, newAmount),
    OrderType: 'Stop',
    OrderPrice: newPrice,
    OrderDuration: { DurationType: 'GoodTillCancel' },
    ManualOrder: false,
    ExternalReference: `FX-SL-${symbol}-${stageLabel}-${Date.now()}`
  });

  if (newResult.body?.OrderId) {
    return true;
  }
  console.error(`  ❌ Failed to place new SL: ${newResult.status}`);
  return false;
}

async function moveTpOrder(token, oldOrderId, uic, buySell, tpPrice, newAmount, symbol) {
  const delResult = await saxoDelete(
    `/trade/v2/orders/${oldOrderId}?AccountKey=${encodeURIComponent(ACCOUNT_KEY)}`,
    token
  );
  if (delResult.status !== 200) return false;

  const newResult = await saxoPost('/trade/v2/orders', token, {
    AccountKey: ACCOUNT_KEY,
    Uic: uic,
    AssetType: 'FxSpot',
    BuySell: buySell,
    Amount: Math.max(1000, newAmount),
    OrderType: 'Limit',
    OrderPrice: tpPrice,
    OrderDuration: { DurationType: 'GoodTillCancel' },
    ManualOrder: false,
    ExternalReference: `FX-TP-${symbol}-UPD-${Date.now()}`
  });

  return !!newResult.body?.OrderId;
}

const UIC_MAP = {
  'EURUSD': 21, 'USDJPY': 42, 'GBPUSD': 31, 'AUDUSD': 4,  'USDCAD': 38,
  'USDCHF': 39, 'NZDUSD': 37, 'EURJPY': 18, 'GBPJPY': 26, 'AUDJPY': 2,
  'EURGBP': 17, 'EURAUD': 12, 'EURCHF': 14, 'EURCAD': 13, 'GBPAUD': 22,
  'GBPCAD': 23, 'GBPCHF': 24, 'GBPNZD': 28, 'AUDNZD': 3,  'AUDCAD': 1,
  'AUDCHF': 5027,'NZDJPY': 36, 'NZDCAD': 33, 'NZDCHF': 34, 'CADJPY': 6,
  'CADCHF': 5,  'CHFJPY': 8
};

let _ordersCache = null;

async function getAllOrders(token) {
  if (_ordersCache) return _ordersCache;
  const r = await saxoGet(`/port/v1/orders/me?ClientKey=${CLIENT_KEY}&FieldGroups=DisplayAndFormat,ExchangeInfo`, token);
  if (r.status !== 200) return [];
  _ordersCache = r.body.Data || [];
  return _ordersCache;
}

async function findSlOrder(token, symbol, amount) {
  const orders = await getAllOrders(token);
  const slOrders = orders.filter(o =>
    o.ExternalReference?.includes('FX-SL-' + symbol)
  );

  if (slOrders.length === 0) return null;

  const exact = slOrders.find(o => o.Amount === amount);
  if (exact) return exact;

  slOrders.sort((a, b) => (b.Amount || 0) - (a.Amount || 0));
  return slOrders[0];
}

async function findTpOrder(token, symbol) {
  const orders = await getAllOrders(token);
  const tpOrders = orders.filter(o =>
    o.ExternalReference?.includes('FX-TP-' + symbol)
  );

  return tpOrders[0] || null;
}

async function main() {
  const token = await getToken();

  const positions = await pool.query(`
    SELECT id, symbol, direction, entry_price, stop_loss, take_profit, volume,
           saxo_position_id, partial_stage
    FROM fx_positions
    WHERE status = 'open'
      AND stop_loss IS NOT NULL
      AND take_profit IS NOT NULL
      AND saxo_position_id IS NOT NULL
    ORDER BY symbol
  `);

  if (positions.rows.length === 0) {

    return { actions: 0, alerts: [] };
  }

  const positionsResult = await saxoGet(
    `/port/v1/positions/me?ClientKey=${CLIENT_KEY}&FieldGroups=PositionBase,PositionView,DisplayAndFormat`,
    token
  );
  const saxoPositions = (positionsResult.body?.Data || []);
  const priceMap = new Map();
  for (const sp of saxoPositions) {
    priceMap.set(sp.PositionId?.toString(), {
      bid: sp.PositionView?.Bid,
      ask: sp.PositionView?.Ask,
      currentPrice: sp.PositionView?.CurrentPrice,
      amount: Math.abs(sp.PositionBase?.Amount || 0)
    });
  }

  let actions = 0;
  const alerts = [];

  for (const pos of positions.rows) {
    const entry = parseFloat(pos.entry_price);
    const tp = parseFloat(pos.take_profit);
    const sl = parseFloat(pos.stop_loss);
    const currentStage = pos.partial_stage || 0;
    const isLong = pos.direction === 'long';
    const isJpy = pos.symbol.endsWith('JPY');
    const pipSize = isJpy ? 0.01 : 0.0001;
    const decimals = isJpy ? 3 : 5;

    const saxoData = priceMap.get(pos.saxo_position_id);
    if (!saxoData) {
      continue; // Position not found on Saxo
    }

    const currentPrice = isLong ? saxoData.bid : saxoData.ask;
    const currentVolume = saxoData.amount;

    if (!currentPrice) continue;

    const totalDistance = Math.abs(tp - entry);
    const currentDistance = isLong
      ? (currentPrice - entry)
      : (entry - currentPrice);

    if (totalDistance === 0) continue;

    const progress = currentDistance / totalDistance;

    for (let i = currentStage; i < STAGES.length; i++) {
      const stage = STAGES[i];

      if (progress >= stage.pct) {
        const stageNum = i + 1;

        const closeVolume = Math.max(1000, Math.round((parseFloat(pos.volume) * stage.closePct) / 1000) * 1000);

        if (closeVolume > 0 && closeVolume <= currentVolume) {
          const uic = UIC_MAP[pos.symbol];
          if (!uic) {
            console.error(`  ❌ Unknown UIC for ${pos.symbol}`);
            continue;
          }

          const closeSide = isLong ? 'Sell' : 'Buy';

          const closeResult = await saxoPost('/trade/v2/orders', token, {
            AccountKey: ACCOUNT_KEY,
            Uic: uic,
            AssetType: 'FxSpot',
            BuySell: closeSide,
            Amount: closeVolume,
            OrderType: 'Market',
            OrderDuration: { DurationType: 'DayOrder' },
            ManualOrder: false,
            ExternalReference: `FX-PARTIAL-${pos.symbol}-S${stageNum}-${Date.now()}`
          });

          if (closeResult.body?.OrderId) {
            const pipsGained = Math.abs(currentDistance / pipSize).toFixed(1);

            alerts.push({
              symbol: pos.symbol,
              direction: pos.direction,
              stage: stageNum,
              label: stage.label,
              closedVolume: closeVolume,
              remainingVolume: currentVolume - closeVolume,
              pipsGained: pipsGained,
              currentPrice: currentPrice
            });
          } else {
            console.error(`  ❌ Partial close failed:`, closeResult.status);
            continue; // Don't move SL if close failed
          }
        }

        const newSlLevel = stage.slMoveTo;
        let newSlPrice;
        if (newSlLevel === 0) {
          newSlPrice = isLong ? entry + (2 * pipSize) : entry - (2 * pipSize);
        } else {
          newSlPrice = isLong
            ? entry + (totalDistance * newSlLevel)
            : entry - (totalDistance * newSlLevel);
        }

        const slOrder = await findSlOrder(token, pos.symbol, currentVolume);
        const uic = UIC_MAP[pos.symbol];
        const slSide = isLong ? 'Sell' : 'Buy';
        const newAmount = currentVolume - closeVolume;

        if (slOrder && uic) {

          const moved = await moveSlOrder(
            token, slOrder.OrderId, uic, slSide,
            parseFloat(newSlPrice.toFixed(decimals)), newAmount,
            pos.symbol, stage.label
          );

          if (!moved) {
            console.error(`  ❌ SL move failed!`);
          }
        } else {
          console.warn(`  ⚠️ No SL order found for ${pos.symbol} — cannot move SL`);
        }

        const tpOrder = await findTpOrder(token, pos.symbol);
        if (tpOrder && uic && newAmount > 0 && newAmount !== tpOrder.Amount) {
          const tpMoved = await moveTpOrder(
            token, tpOrder.OrderId, uic, slSide,
            tpOrder.Price, newAmount, pos.symbol
          );
          if (!tpMoved) console.error('Take-profit replacement failed');
        }

        await pool.query(
          'UPDATE fx_positions SET partial_stage = $1, stop_loss = $2, volume = volume - $3 WHERE id = $4',
          [stageNum, parseFloat(newSlPrice.toFixed(decimals)), closeVolume, pos.id]
        );

        actions++;

        _ordersCache = null;

        await new Promise(r => setTimeout(r, 1000));
      } else {
        break; // No more stages to check for this position
      }
    }
  }

  return { actions, alerts };
}

if (require.main === module) {
  if (process.env.ALLOW_SIM_ORDERS !== 'yes') {
    throw new Error('Simulation order changes require explicit opt-in');
  }
  main().then(({ actions }) => {

  }).catch(() => {
    console.error('Position management failed');
    process.exitCode = 1;
  }).finally(() => pool.end());
}
