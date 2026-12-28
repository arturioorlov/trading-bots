const pool = require('./settings').database();

async function buildM1Candles() {
  const now = new Date();
  const lastMinute = new Date(now.getFullYear(), now.getMonth(), now.getDate(),
                              now.getHours(), now.getMinutes() - 1, 0);
  const nextMinute = new Date(lastMinute.getTime() + 60000);

  const result = await pool.query(`
    INSERT INTO fx_candles_m1 (symbol, candle_time, open_price, high_price, low_price, close_price, tick_count)
    SELECT
      symbol,
      date_trunc('minute', tick_time) as candle_time,
      (array_agg(bid ORDER BY tick_time))[1] as open_price,
      MAX(bid) as high_price,
      MIN(bid) as low_price,
      (array_agg(bid ORDER BY tick_time DESC))[1] as close_price,
      COUNT(*) as tick_count
    FROM fx_ticks
    WHERE tick_time >= $1 AND tick_time < $2
    GROUP BY symbol, date_trunc('minute', tick_time)
    ON CONFLICT (symbol, candle_time) DO UPDATE SET
      high_price = GREATEST(fx_candles_m1.high_price, EXCLUDED.high_price),
      low_price = LEAST(fx_candles_m1.low_price, EXCLUDED.low_price),
      close_price = EXCLUDED.close_price,
      tick_count = EXCLUDED.tick_count
    RETURNING symbol;
  `, [lastMinute, nextMinute]);

  if (result.rowCount > 0) {
    console.log(`[M1] Built ${result.rowCount} candles for ${lastMinute.toISOString()}`);
  }
}

async function buildM5Candles() {
  const now = new Date();
  const currentMinute = now.getMinutes();
  const m5Start = new Date(now.getFullYear(), now.getMonth(), now.getDate(),
                           now.getHours(), Math.floor(currentMinute / 5) * 5 - 5, 0);
  const m5End = new Date(m5Start.getTime() + 5 * 60000);

  const result = await pool.query(`
    INSERT INTO fx_candles_m5 (symbol, candle_time, open_price, high_price, low_price, close_price, tick_count)
    SELECT
      symbol,
      $1::timestamp as candle_time,
      (array_agg(open_price ORDER BY candle_time))[1] as open_price,
      MAX(high_price) as high_price,
      MIN(low_price) as low_price,
      (array_agg(close_price ORDER BY candle_time DESC))[1] as close_price,
      SUM(tick_count) as tick_count
    FROM fx_candles_m1
    WHERE candle_time >= $1 AND candle_time < $2
    GROUP BY symbol
    ON CONFLICT (symbol, candle_time) DO UPDATE SET
      high_price = GREATEST(fx_candles_m5.high_price, EXCLUDED.high_price),
      low_price = LEAST(fx_candles_m5.low_price, EXCLUDED.low_price),
      close_price = EXCLUDED.close_price,
      tick_count = EXCLUDED.tick_count
    RETURNING symbol;
  `, [m5Start, m5End]);

  if (result.rowCount > 0) {
    console.log(`[M5] Built ${result.rowCount} candles for ${m5Start.toISOString()}`);
  }
}

async function buildM15Candles() {
  const now = new Date();
  const currentMinute = now.getMinutes();
  const m15Start = new Date(now.getFullYear(), now.getMonth(), now.getDate(),
                            now.getHours(), Math.floor(currentMinute / 15) * 15 - 15, 0);
  const m15End = new Date(m15Start.getTime() + 15 * 60000);

  const result = await pool.query(`
    INSERT INTO fx_candles_m15 (symbol, candle_time, open_price, high_price, low_price, close_price, tick_count)
    SELECT
      symbol,
      $1::timestamp as candle_time,
      (array_agg(open_price ORDER BY candle_time))[1] as open_price,
      MAX(high_price) as high_price,
      MIN(low_price) as low_price,
      (array_agg(close_price ORDER BY candle_time DESC))[1] as close_price,
      SUM(tick_count) as tick_count
    FROM fx_candles_m5
    WHERE candle_time >= $1 AND candle_time < $2
    GROUP BY symbol
    ON CONFLICT (symbol, candle_time) DO UPDATE SET
      high_price = GREATEST(fx_candles_m15.high_price, EXCLUDED.high_price),
      low_price = LEAST(fx_candles_m15.low_price, EXCLUDED.low_price),
      close_price = EXCLUDED.close_price,
      tick_count = EXCLUDED.tick_count
    RETURNING symbol;
  `, [m15Start, m15End]);

  if (result.rowCount > 0) {
    console.log(`[M15] Built ${result.rowCount} candles for ${m15Start.toISOString()}`);
  }
}

async function buildM30Candles() {
  const now = new Date();
  const currentMinute = now.getMinutes();
  const m30Start = new Date(now.getFullYear(), now.getMonth(), now.getDate(),
                            now.getHours(), Math.floor(currentMinute / 30) * 30 - 30, 0);
  const m30End = new Date(m30Start.getTime() + 30 * 60000);

  const result = await pool.query(`
    INSERT INTO fx_candles_m30 (symbol, candle_time, open_price, high_price, low_price, close_price, tick_count)
    SELECT
      symbol,
      $1::timestamp as candle_time,
      (array_agg(open_price ORDER BY candle_time))[1] as open_price,
      MAX(high_price) as high_price,
      MIN(low_price) as low_price,
      (array_agg(close_price ORDER BY candle_time DESC))[1] as close_price,
      SUM(tick_count) as tick_count
    FROM fx_candles_m15
    WHERE candle_time >= $1 AND candle_time < $2
    GROUP BY symbol
    ON CONFLICT (symbol, candle_time) DO UPDATE SET
      high_price = GREATEST(fx_candles_m30.high_price, EXCLUDED.high_price),
      low_price = LEAST(fx_candles_m30.low_price, EXCLUDED.low_price),
      close_price = EXCLUDED.close_price,
      tick_count = EXCLUDED.tick_count
    RETURNING symbol;
  `, [m30Start, m30End]);

  if (result.rowCount > 0) {
    console.log(`[M30] Built ${result.rowCount} candles for ${m30Start.toISOString()}`);
  }
}

async function buildH1Candles() {
  const now = new Date();
  const lastHour = new Date(now.getFullYear(), now.getMonth(), now.getDate(), now.getHours() - 1, 0, 0);
  const nextHour = new Date(lastHour.getTime() + 3600000);

  const result = await pool.query(`
    INSERT INTO fx_candles_cache (symbol, uic, timeframe, candle_time, open_price, high_price, low_price, close_price)
    SELECT
      m.symbol,
      i.uic,
      'H1',
      date_trunc('hour', m.candle_time) as candle_time,
      (array_agg(m.open_price ORDER BY m.candle_time))[1] as open_price,
      MAX(m.high_price) as high_price,
      MIN(m.low_price) as low_price,
      (array_agg(m.close_price ORDER BY m.candle_time DESC))[1] as close_price
    FROM fx_candles_m1 m
    JOIN fx_instruments i ON i.symbol = m.symbol
    WHERE m.candle_time >= $1 AND m.candle_time < $2
    GROUP BY m.symbol, i.uic, date_trunc('hour', m.candle_time)
    ON CONFLICT (symbol, timeframe, candle_time) DO UPDATE SET
      high_price = GREATEST(fx_candles_cache.high_price, EXCLUDED.high_price),
      low_price = LEAST(fx_candles_cache.low_price, EXCLUDED.low_price),
      close_price = EXCLUDED.close_price,
      fetched_at = now()
    RETURNING symbol;
  `, [lastHour, nextHour]);

  console.log(`[H1] Built ${result.rowCount} candles for ${lastHour.toISOString()}`);
}

async function buildH4Candles() {
  const now = new Date();
  const currentHour = now.getHours();
  const h4Start = new Date(now.getFullYear(), now.getMonth(), now.getDate(),
                           Math.floor(currentHour / 4) * 4 - 4, 0, 0);
  const h4End = new Date(h4Start.getTime() + 4 * 3600000);

  const result = await pool.query(`
    INSERT INTO fx_candles_cache (symbol, uic, timeframe, candle_time, open_price, high_price, low_price, close_price)
    SELECT
      c.symbol,
      c.uic,
      'H4',
      $1::timestamp as candle_time,
      (array_agg(c.open_price ORDER BY c.candle_time))[1] as open_price,
      MAX(c.high_price) as high_price,
      MIN(c.low_price) as low_price,
      (array_agg(c.close_price ORDER BY c.candle_time DESC))[1] as close_price
    FROM fx_candles_cache c
    WHERE c.timeframe = 'H1'
      AND c.candle_time >= $1 AND c.candle_time < $2
    GROUP BY c.symbol, c.uic
    ON CONFLICT (symbol, timeframe, candle_time) DO UPDATE SET
      high_price = GREATEST(fx_candles_cache.high_price, EXCLUDED.high_price),
      low_price = LEAST(fx_candles_cache.low_price, EXCLUDED.low_price),
      close_price = EXCLUDED.close_price,
      fetched_at = now()
    RETURNING symbol;
  `, [h4Start, h4End]);

  console.log(`[H4] Built ${result.rowCount} candles for ${h4Start.toISOString()}`);
}

async function buildD1Candles() {
  const now = new Date();
  const yesterday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 1, 0, 0, 0);
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate(), 0, 0, 0);

  const result = await pool.query(`
    INSERT INTO fx_candles_cache (symbol, uic, timeframe, candle_time, open_price, high_price, low_price, close_price)
    SELECT
      c.symbol,
      c.uic,
      'D1',
      $1::timestamp as candle_time,
      (array_agg(c.open_price ORDER BY c.candle_time))[1] as open_price,
      MAX(c.high_price) as high_price,
      MIN(c.low_price) as low_price,
      (array_agg(c.close_price ORDER BY c.candle_time DESC))[1] as close_price
    FROM fx_candles_cache c
    WHERE c.timeframe = 'H4'
      AND c.candle_time >= $1 AND c.candle_time < $2
    GROUP BY c.symbol, c.uic
    HAVING COUNT(*) >= 4
    ON CONFLICT (symbol, timeframe, candle_time) DO UPDATE SET
      high_price = GREATEST(fx_candles_cache.high_price, EXCLUDED.high_price),
      low_price = LEAST(fx_candles_cache.low_price, EXCLUDED.low_price),
      close_price = EXCLUDED.close_price,
      fetched_at = now()
    RETURNING symbol;
  `, [yesterday, today]);

  console.log(`[D1] Built ${result.rowCount} candles for ${yesterday.toISOString().split('T')[0]}`);
}

async function buildW1Candles() {
  const now = new Date();
  const dayOfWeek = now.getDay(); // 0=Sun, 1=Mon, ...

  const daysToMonday = dayOfWeek === 0 ? 6 : dayOfWeek - 1;
  const lastMonday = new Date(now.getFullYear(), now.getMonth(), now.getDate() - daysToMonday - 7, 0, 0, 0);
  const thisMonday = new Date(lastMonday.getTime() + 7 * 24 * 3600000);

  const result = await pool.query(`
    INSERT INTO fx_candles_cache (symbol, uic, timeframe, candle_time, open_price, high_price, low_price, close_price)
    SELECT
      c.symbol,
      c.uic,
      'W1',
      $1::timestamp as candle_time,
      (array_agg(c.open_price ORDER BY c.candle_time))[1] as open_price,
      MAX(c.high_price) as high_price,
      MIN(c.low_price) as low_price,
      (array_agg(c.close_price ORDER BY c.candle_time DESC))[1] as close_price
    FROM fx_candles_cache c
    WHERE c.timeframe = 'D1'
      AND c.candle_time >= $1 AND c.candle_time < $2
    GROUP BY c.symbol, c.uic
    HAVING COUNT(*) >= 3
    ON CONFLICT (symbol, timeframe, candle_time) DO UPDATE SET
      high_price = GREATEST(fx_candles_cache.high_price, EXCLUDED.high_price),
      low_price = LEAST(fx_candles_cache.low_price, EXCLUDED.low_price),
      close_price = EXCLUDED.close_price,
      fetched_at = now()
    RETURNING symbol;
  `, [lastMonday, thisMonday]);

  console.log(`[W1] Built ${result.rowCount} candles for week of ${lastMonday.toISOString().split('T')[0]}`);
}

async function tick() {
  try {
    await buildM1Candles();

    const now = new Date();
    const minute = now.getMinutes();
    const hour = now.getHours();
    const dayOfWeek = now.getDay();

    if (minute % 5 === 0) {
      await buildM5Candles();
    }

    if (minute % 15 === 0) {
      await buildM15Candles();
    }

    if (minute % 30 === 0) {
      await buildM30Candles();
    }

    if (minute === 1) {
      await buildH1Candles();
    }

    if (minute === 2 && hour % 4 === 0) {
      await buildH4Candles();
    }

    if (minute === 3 && hour === 0) {
      await buildD1Candles();
    }

    if (minute === 4 && hour === 0 && dayOfWeek === 1) {
      await buildW1Candles();
    }
  } catch (err) {
    console.error('[ERROR]', err.message);
  }
}

console.log('[CANDLE-BUILDER] Starting with D1/W1 support...');
tick(); // Run immediately
setInterval(tick, 60000); // Then every minute
