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

async function fillGap(gap) {

  const { rows: instruments } = await pool.query('SELECT symbol, uic FROM fx_instruments');

  const startMs = new Date(gap.start_time).getTime();
  const endMs = gap.end_time ? new Date(gap.end_time).getTime() : Date.now();
  const hoursNeeded = Math.ceil((endMs - startMs) / 3600000) + 1;

  let totalInserted = 0;

  for (const inst of instruments) {
    try {
      const count = Math.min(hoursNeeded, 1200);
      const data = await fetchCandles(inst.uic, 60, count);

      if (!data || !data.Data) {
        console.log(`  [${inst.symbol}] No data returned`);
        continue;
      }

      const candles = data.Data;
      let inserted = 0;

      for (const c of candles) {
        const candleTime = new Date(c.Time);
        if (candleTime < new Date(gap.start_time) || (gap.end_time && candleTime > new Date(gap.end_time))) continue;

        const res = await pool.query(`
          INSERT INTO fx_candles_cache (symbol, uic, timeframe, candle_time, open_price, high_price, low_price, close_price)
          VALUES ($1, $2, 'H1', $3, $4, $5, $6, $7)
          ON CONFLICT (symbol, timeframe, candle_time) DO UPDATE SET
            open_price = EXCLUDED.open_price, high_price = EXCLUDED.high_price,
            low_price = EXCLUDED.low_price, close_price = EXCLUDED.close_price, fetched_at = now()
        `, [inst.symbol, inst.uic, candleTime, c.OpenBid || c.Open, c.HighBid || c.High, c.LowBid || c.Low, c.CloseBid || c.Close]);
        inserted++;
      }

      if (inserted > 0) {
        console.log(`  [${inst.symbol}] Inserted ${inserted} H1 candles`);
        totalInserted += inserted;
      }

      await new Promise(r => setTimeout(r, 500));
    } catch (err) {
      console.error(`  [${inst.symbol}] Error: ${err.message}`);
    }
  }

  await pool.query('UPDATE fx_data_gaps SET filled = true WHERE id = $1', [gap.id]);

}

async function main() {
  const { rows: gaps } = await pool.query(
    'SELECT * FROM fx_data_gaps WHERE filled = false ORDER BY start_time'
  );

  if (gaps.length === 0) {
    console.log('[GAP-FILLER] No unfilled gaps found.');
    await pool.end();
    return;
  }

  console.log(`[GAP-FILLER] Found ${gaps.length} unfilled gaps`);

  for (const gap of gaps) {
    await fillGap(gap);
  }

  await pool.end();
  console.log('[GAP-FILLER] Done.');
}

main().catch(err => { console.error(err); process.exit(1); });
