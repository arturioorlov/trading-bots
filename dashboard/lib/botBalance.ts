import crypto from 'crypto';
import { queryPetyabot, queryGoldbot, queryDashboard } from '@/lib/db';
import { BOTS, type BotId } from '@/lib/bots';

export interface BalanceSnapshot {
  botId: BotId;
  balance: number | null;
  equity: number | null;
  unrealizedProfit: number | null;
  availableMargin: number | null;
  currency: string;
  asOf: string; // ISO timestamp
  source: 'live-api' | 'cached' | 'error';
  error?: string;
}

interface CacheEntry {
  snapshot: BalanceSnapshot;
  fetchedAt: number;
}
const CACHE_TTL_MS = 30_000;
const cache = new Map<BotId, CacheEntry>();

function getCached(botId: BotId): BalanceSnapshot | null {
  const entry = cache.get(botId);
  if (!entry) return null;
  if (Date.now() - entry.fetchedAt > CACHE_TTL_MS) return null;
  return { ...entry.snapshot, source: 'cached' };
}

function setCached(botId: BotId, snapshot: BalanceSnapshot) {
  cache.set(botId, { snapshot, fetchedAt: Date.now() });
}

interface BingXBalanceRow {
  userId: string;
  asset: string;
  balance: string;
  equity: string;
  unrealizedProfit: string;
  availableMargin: string;
  usedMargin: string;
}

async function fetchBingXBalance(apiKey: string, secretKey: string): Promise<{
  balance: number;
  equity: number;
  unrealizedProfit: number;
  availableMargin: number;
}> {
  const timestamp = Date.now();
  const query = `timestamp=${timestamp}`;
  const signature = crypto.createHmac('sha256', secretKey).update(query).digest('hex');
  const url = `https://open-api-vst.bingx.com/openApi/swap/v3/user/balance?${query}&signature=${signature}`;

  const resp = await fetch(url, {
    method: 'GET',
    headers: { 'X-BX-APIKEY': apiKey },
    signal: AbortSignal.timeout(10_000),
  });
  if (!resp.ok) throw new Error(`BingX HTTP ${resp.status}`);
  const data = (await resp.json()) as { code: number; msg: string; data: BingXBalanceRow[] };
  if (data.code !== 0) throw new Error(`BingX error ${data.code}: ${data.msg}`);
  const row = data.data?.[0];
  if (!row) throw new Error('BingX: empty data array');
  return {
    balance: parseFloat(row.balance),
    equity: parseFloat(row.equity),
    unrealizedProfit: parseFloat(row.unrealizedProfit),
    availableMargin: parseFloat(row.availableMargin),
  };
}

interface SaxoBalanceResponse {
  Currency: string;
  CashBalance: number;
  TotalValue: number;
  UnrealizedMarginProfitLoss: number;
  MarginAvailableForTrading: number;
  NetPositionsCount: number;
}

async function fetchSaxoBalance(token: string, accountKey: string): Promise<{
  balance: number;
  equity: number;
  unrealizedProfit: number;
  availableMargin: number;
  currency: string;
}> {
  const url = 'https://gateway.saxobank.com/sim/openapi/port/v1/balances?ClientKey=' + encodeURIComponent(accountKey);
  const resp = await fetch(url, {
    method: 'GET',
    headers: { Authorization: `Bearer ${token}` },
    signal: AbortSignal.timeout(10_000),
  });
  if (!resp.ok) throw new Error(`Saxo HTTP ${resp.status}`);
  const data = (await resp.json()) as SaxoBalanceResponse;
  return {
    balance: data.CashBalance,
    equity: data.TotalValue,
    unrealizedProfit: data.UnrealizedMarginProfitLoss,
    availableMargin: data.MarginAvailableForTrading,
    currency: data.Currency,
  };
}

async function getBingXCreds(botId: BotId): Promise<{ apiKey: string; secretKey: string }> {
  if (botId === 'petyabot') {
    const r = await queryPetyabot(
      "SELECT api_key, secret_key FROM api_config WHERE env='prod-vst' ORDER BY id DESC LIMIT 1"
    );
    if (!r.rows[0]) throw new Error('petyabot: api_config row missing');
    return { apiKey: r.rows[0].api_key, secretKey: r.rows[0].secret_key };
  }

  const r = await queryDashboard(
    'SELECT api_key, secret_key FROM bot_api_keys WHERE bot_id=$1',
    [botId]
  );
  if (!r.rows[0]) throw new Error(`${botId}: bot_api_keys row missing`);
  return { apiKey: r.rows[0].api_key, secretKey: r.rows[0].secret_key };
}

async function getSaxoCreds(): Promise<{ token: string; accountKey: string }> {
  const r = await queryGoldbot('SELECT access_token FROM saxo_token WHERE id=1');
  if (!r.rows[0]) throw new Error('goldbot: saxo_token row missing');


  const accountKey = process.env.SAXO_ACCOUNT_KEY;
  if (!accountKey) throw new Error('Missing SAXO_ACCOUNT_KEY');
  return { token: r.rows[0].access_token, accountKey };
}

export async function getBotBalance(botId: BotId): Promise<BalanceSnapshot> {

  const cached = getCached(botId);
  if (cached) return cached;

  const meta = BOTS[botId];
  const asOf = new Date().toISOString();

  try {
    if (meta.exchange === 'BingX') {
      const creds = await getBingXCreds(botId);
      const data = await fetchBingXBalance(creds.apiKey, creds.secretKey);
      const snapshot: BalanceSnapshot = {
        botId,
        balance: data.balance,
        equity: data.equity,
        unrealizedProfit: data.unrealizedProfit,
        availableMargin: data.availableMargin,
        currency: 'USDT',
        asOf,
        source: 'live-api',
      };
      setCached(botId, snapshot);
      return snapshot;
    }
    if (meta.exchange === 'Saxo') {
      const creds = await getSaxoCreds();
      const data = await fetchSaxoBalance(creds.token, creds.accountKey);
      const snapshot: BalanceSnapshot = {
        botId,
        balance: data.balance,
        equity: data.equity,
        unrealizedProfit: data.unrealizedProfit,
        availableMargin: data.availableMargin,
        currency: data.currency,
        asOf,
        source: 'live-api',
      };
      setCached(botId, snapshot);
      return snapshot;
    }
    throw new Error(`Unknown exchange ${meta.exchange}`);
  } catch (e) {
    const err = (e as Error).message;
    return {
      botId,
      balance: null,
      equity: null,
      unrealizedProfit: null,
      availableMargin: null,
      currency: meta.currency,
      asOf,
      source: 'error',
      error: err,
    };
  }
}

/**
 * Fetch all 4 bots in parallel. Failures for individual bots do not break the batch.
 */
export async function getAllBotBalances(): Promise<Record<BotId, BalanceSnapshot>> {
  const [gb, pb, vb, eb] = await Promise.all([
    getBotBalance('goldbot'),
    getBotBalance('petyabot'),
    getBotBalance('vasjabot'),
    getBotBalance('efimbot'),
  ]);
  return { goldbot: gb, petyabot: pb, vasjabot: vb, efimbot: eb };
}
