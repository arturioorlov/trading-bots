const { required, database } = require('./settings');
const pool = database();
const WEBHOOK_URL = required('CANDLE_FEED_URL');

async function fetchCandles(uic, horizon, count) {
  const resp = await fetch(WEBHOOK_URL, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ uic, horizon, count })
  });
  if (!resp.ok) throw new Error(`Candle feed response ${resp.status}`);
  return resp.json();
}

async function loadForInstrument(symbol, uic, timeframe, horizon, count) {
  try {
    const data = await fetchCandles(uic, horizon, count);

    if (!data || !data.Data || data.Data.length === 0) {
      console.log(`  [${symbol}/${timeframe}] No data returned`);
      return 0;
    }

    const candles = data.Data;
    let inserted = 0;

    const values = [];
    const params = [];
    let paramIdx = 1;

    for (const c of candles) {
      values.push(`($${paramIdx}, $${paramIdx+1}, $${paramIdx+2}, $${paramIdx+3}, $${paramIdx+4}, $${paramIdx+5}, $${paramIdx+6}, $${paramIdx+7})`);
      params.push(symbol, uic, timeframe, new Date(c.Time), c.OpenBid || c.Open, c.HighBid || c.High, c.LowBid || c.Low, c.CloseBid || c.Close);
      paramIdx += 8;
    }

    if (values.length > 0) {
      const result = await pool.query(`
        INSERT INTO fx_candles_cache (symbol, uic, timeframe, candle_time, open_price, high_price, low_price, close_price)
        VALUES ${values.join(', ')}
        ON CONFLICT (symbol, timeframe, candle_time) DO UPDATE SET
          open_price = EXCLUDED.open_price, high_price = EXCLUDED.high_price,
          low_price = EXCLUDED.low_price, close_price = EXCLUDED.close_price, fetched_at = now()
      `, params);
      inserted = result.rowCount;
    }

    console.log(`  [${symbol}/${timeframe}] Loaded ${inserted} candles`);
    return inserted;
  } catch (err) {
    console.error(`  [${symbol}/${timeframe}] Error: ${err.message}`);
    return 0;
  }
}

async function main() {
  const { rows: instruments } = await pool.query('SELECT symbol, uic FROM fx_instruments ORDER BY symbol');
  console.log(`[HISTORY] Loading history for ${instruments.length} instruments...`);

  let totalH4 = 0, totalH1 = 0;

  console.log('\n=== Loading H4 candles (30 days) ===');
  for (const inst of instruments) {
    totalH4 += await loadForInstrument(inst.symbol, inst.uic, 'H4', 240, 180);
    await new Promise(r => setTimeout(r, 500));
  }

  console.log('\n=== Loading H1 candles (7 days) ===');
  for (const inst of instruments) {
    totalH1 += await loadForInstrument(inst.symbol, inst.uic, 'H1', 60, 168);
    await new Promise(r => setTimeout(r, 500));
  }

  console.log(`\n[HISTORY] Done! H4: ${totalH4} candles, H1: ${totalH1} candles`);
  await pool.end();
}

main().catch(err => { console.error(err); process.exit(1); });
