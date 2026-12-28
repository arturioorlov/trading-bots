const https = require('https');
const { required } = require('./settings');
const UIC_MAP = {
  'EURUSD': 21, 'USDJPY': 42, 'GBPUSD': 31, 'AUDUSD': 4,  'USDCAD': 38,
  'USDCHF': 39, 'NZDUSD': 37, 'EURJPY': 18, 'GBPJPY': 26, 'AUDJPY': 2,
  'EURGBP': 17, 'EURAUD': 12, 'EURCHF': 14, 'EURCAD': 13, 'GBPAUD': 22,
  'GBPCAD': 23, 'GBPCHF': 24, 'GBPNZD': 28, 'AUDNZD': 3,  'AUDCAD': 1,
  'AUDCHF': 5027,'NZDJPY': 36, 'NZDCAD': 33, 'NZDCHF': 34, 'CADJPY': 6,
  'CADCHF': 5,  'CHFJPY': 8
};
async function httpsGet(token, path) {
  return new Promise((resolve, reject) => {
    const options = {
      hostname: 'gateway.saxobank.com',
      path,
      headers: { 'Authorization': 'Bearer ' + token }
    };
    https.get(options, res => {
      let d = '';
      res.on('data', c => d += c);
      res.on('end', () => {
        try { resolve({ status: res.statusCode, body: JSON.parse(d) }); }
        catch(e) { resolve({ status: res.statusCode, body: {} }); }
      });
    }).on('error', reject);
  });
}

async function main() {
  const token = required('SAXO_ACCESS_TOKEN');
  const uics = Object.values(UIC_MAP).join(',');

  const result = await httpsGet(token,
    `/sim/openapi/trade/v1/infoprices/list?Uics=${uics}&AssetType=FxSpot&FieldGroups=DisplayAndFormat,Quote`
  );

  const quotes = [];
  if (result.body.Data) {
    result.body.Data.forEach(item => {
      const sym = item.DisplayAndFormat?.Symbol;
      const q = item.Quote;
      if (sym && q) {
        const bid = q.Bid;
        const ask = q.Ask;
        const mid = q.Mid || ((bid + ask) / 2);
        quotes.push({ Symbol: sym, Bid: bid, Ask: ask, Mid: mid });
      }
    });
  }

  console.log(JSON.stringify(quotes, null, 2));
}

main().catch(e => {
  console.error('Error:', e.message);
  process.exit(1);
});
