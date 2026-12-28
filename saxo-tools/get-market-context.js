const https = require('https');

const SYMBOLS = {
  'WTI_OIL':    { yahoo: 'CL=F',     name: 'WTI Crude Oil' },
  'BRENT':      { yahoo: 'BZ=F',     name: 'Brent Crude' },
  'GOLD':       { yahoo: 'GC=F',     name: 'Gold' },
  'SILVER':     { yahoo: 'SI=F',     name: 'Silver' },
  'IRON_ORE':   { yahoo: 'GWA.AX',   name: 'Iron Ore proxy (GWA)' },
  'COPPER':     { yahoo: 'HG=F',     name: 'Copper' },
  'SP500':      { yahoo: '^GSPC',    name: 'S&P 500' },
  'VIX':        { yahoo: '^VIX',     name: 'VIX (Fear Index)' },
  'NIKKEI':     { yahoo: '^N225',    name: 'Nikkei 225' },
  'DAX':        { yahoo: '^GDAXI',   name: 'DAX 40' },
  'FTSE':       { yahoo: '^FTSE',    name: 'FTSE 100' },
  'US10Y':      { yahoo: '^TNX',     name: 'US 10Y Yield' },
  'EU_STOXX':   { yahoo: '^STOXX50E', name: 'Euro Stoxx 50' },
  'DXY':        { yahoo: 'DX-Y.NYB', name: 'Dollar Index' },
  'FONTERRA':   { yahoo: 'FSF.NZ',   name: 'Fonterra (NZD dairy proxy)' },
};

function fetchYahoo(symbol) {
  return new Promise((resolve, reject) => {
    const url = `https://query1.finance.yahoo.com/v8/finance/chart/${encodeURIComponent(symbol)}?range=2d&interval=1d`;
    const req = https.get(url, { headers: { 'User-Agent': 'Mozilla/5.0' } }, res => {
      let data = '';
      res.on('data', chunk => data += chunk);
      res.on('end', () => {
        try {
          const json = JSON.parse(data);
          const result = json.chart?.result?.[0];
          if (!result) { resolve(null); return; }

          const meta = result.meta;
          const price = meta.regularMarketPrice;
          const prevClose = meta.chartPreviousClose || meta.previousClose;
          const change = prevClose ? ((price - prevClose) / prevClose * 100) : null;

          resolve({ price, prevClose, change });
        } catch { resolve(null); }
      });
    });
    req.on('error', () => resolve(null));
    req.setTimeout(8000, () => { req.destroy(); resolve(null); });
  });
}

async function run() {
  const results = [];

  const promises = Object.entries(SYMBOLS).map(async ([key, info]) => {
    const data = await fetchYahoo(info.yahoo);
    if (data) {
      results.push({
        symbol: key,
        name: info.name,
        price: data.price,
        change: data.change,
      });
    } else {
      results.push({ symbol: key, name: info.name, error: 'unavailable' });
    }
  });

  await Promise.all(promises);

  const order = Object.keys(SYMBOLS);
  results.sort((a, b) => order.indexOf(a.symbol) - order.indexOf(b.symbol));

  console.log('📊 MARKET CONTEXT');
  console.log('');

  for (const r of results) {
    if (r.error) {
      console.log(`  ${r.symbol} (${r.name}): ❌ ${r.error}`);
    } else {
      const changeStr = r.change !== null
        ? ` (${r.change >= 0 ? '+' : ''}${r.change.toFixed(2)}%)`
        : '';
      console.log(`  ${r.symbol} (${r.name}): ${r.price}${changeStr}`);
    }
  }

  console.log('');
  console.log('🔗 CORRELATIONS:');

  const oil = results.find(r => r.symbol === 'WTI_OIL' && !r.error);
  const gold = results.find(r => r.symbol === 'GOLD' && !r.error);
  const vix = results.find(r => r.symbol === 'VIX' && !r.error);
  const sp500 = results.find(r => r.symbol === 'SP500' && !r.error);
  const dxy = results.find(r => r.symbol === 'DXY' && !r.error);
  const us10y = results.find(r => r.symbol === 'US10Y' && !r.error);

  if (oil && oil.change !== null) {
    if (oil.change > 1) console.log('  🛢️ Oil UP → CAD bullish, NOK bullish');
    else if (oil.change < -1) console.log('  🛢️ Oil DOWN → CAD bearish, NOK bearish');
    else console.log('  🛢️ Oil flat → neutral for CAD/NOK');
  }

  if (gold && gold.change !== null) {
    if (gold.change > 0.5) console.log('  🥇 Gold UP → AUD bullish, risk-off (JPY/CHF bullish)');
    else if (gold.change < -0.5) console.log('  🥇 Gold DOWN → AUD bearish, risk-on');
    else console.log('  🥇 Gold flat → neutral');
  }

  if (vix && vix.change !== null) {
    if (vix.price > 25) console.log('  😱 VIX HIGH (>25) → Risk-off! JPY/CHF bullish, AUD/NZD bearish');
    else if (vix.price < 15) console.log('  😎 VIX LOW (<15) → Risk-on! AUD/NZD bullish, JPY/CHF bearish');
    else console.log('  📊 VIX normal → no extreme sentiment');
  }

  if (dxy && dxy.change !== null) {
    if (dxy.change > 0.3) console.log('  💵 DXY UP → USD bullish across board');
    else if (dxy.change < -0.3) console.log('  💵 DXY DOWN → USD bearish, EUR/GBP/AUD bullish');
    else console.log('  💵 DXY flat → no clear USD direction');
  }

  if (us10y && us10y.change !== null) {
    if (us10y.change > 2) console.log('  📈 US10Y UP → USD bullish (higher yields attract capital)');
    else if (us10y.change < -2) console.log('  📉 US10Y DOWN → USD bearish, JPY bullish');
  }

  const ironOre = results.find(r => r.symbol === 'IRON_ORE' && !r.error);
  const copper = results.find(r => r.symbol === 'COPPER' && !r.error);
  const ftse = results.find(r => r.symbol === 'FTSE' && !r.error);
  const nikkei = results.find(r => r.symbol === 'NIKKEI' && !r.error);

  if (ironOre && ironOre.change !== null) {
    if (ironOre.change > 1) console.log('  ⛏️ Iron Ore UP → AUD bullish (main export)');
    else if (ironOre.change < -1) console.log('  ⛏️ Iron Ore DOWN → AUD bearish');
  }

  if (copper && copper.change !== null) {
    if (copper.change > 1) console.log('  🔶 Copper UP → AUD bullish, global growth');
    else if (copper.change < -1) console.log('  🔶 Copper DOWN → AUD bearish, slowdown fears');
  }

  if (ftse && ftse.change !== null) {
    if (ftse.change > 0.5) console.log('  🇬🇧 FTSE UP → GBP supported');
    else if (ftse.change < -0.5) console.log('  🇬🇧 FTSE DOWN → GBP pressure');
  }

  if (nikkei && nikkei.change !== null) {
    if (nikkei.change > 1) console.log('  🇯🇵 Nikkei UP → JPY bearish (inverse correlation)');
    else if (nikkei.change < -1) console.log('  🇯🇵 Nikkei DOWN → JPY bullish (safe haven)');
  }

  console.log('');
  console.log('JSON:' + JSON.stringify(results));
}

run().catch(e => { console.error(e); process.exit(1); });
