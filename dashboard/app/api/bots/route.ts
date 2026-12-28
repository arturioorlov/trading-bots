import { NextResponse } from 'next/server';
import { queryGoldbot, queryPetyabot, queryVasjabot, queryEfimbot } from '@/lib/db';
import { BOTS, type BotId } from '@/lib/bots';
import { getAllBotBalances, type BalanceSnapshot } from '@/lib/botBalance';

export const dynamic = 'force-dynamic';

function toUTC(ts: unknown): string | null {
  if (!ts) return null;
  if (ts instanceof Date) return ts.toISOString();
  const s = String(ts);
  if (/[zZ]|[+-]\d{2}:?\d{2}$/.test(s)) return s;
  return s.replace(' ', 'T') + 'Z';
}

interface BotDbConfig {
  queryFn: (sql: string, params?: unknown[]) => Promise<{ rows: Record<string, unknown>[] }>;
  tickTsCol: string; // 'tick_time' for goldbot, 'ts' for BingX bots
  sideCol: string; // 'direction' (Buy/Sell) vs 'position_side' (LONG/SHORT)
  longValue: string; // 'Buy' vs 'LONG'
  qtyCol: string; // 'amount' vs 'quantity'
}

const DB_CONFIG: Record<BotId, BotDbConfig> = {
  goldbot: {
    queryFn: queryGoldbot,
    tickTsCol: 'tick_time',
    sideCol: 'direction',
    longValue: 'Buy',
    qtyCol: 'amount',
  },
  petyabot: {
    queryFn: queryPetyabot,
    tickTsCol: 'ts',
    sideCol: 'position_side',
    longValue: 'LONG',
    qtyCol: 'quantity',
  },
  vasjabot: {
    queryFn: queryVasjabot,
    tickTsCol: 'ts',
    sideCol: 'position_side',
    longValue: 'LONG',
    qtyCol: 'quantity',
  },
  efimbot: {
    queryFn: queryEfimbot,
    tickTsCol: 'ts',
    sideCol: 'position_side',
    longValue: 'LONG',
    qtyCol: 'quantity',
  },
};

interface BotStatusResponse {
  bot: BotId;
  name: string;
  fullName: string;
  exchange: string;
  symbol: string;
  currency: string;
  leverage: number;
  virtualPortfolio: number | null;
  egressIp: string;
  status: string;
  lastPrice: number | null;
  lastPriceTime: string | null;
  balance: number | null;
  equity: number | null;
  balanceAsOf: string | null;
  balanceSource: string | null;
  balanceError?: string;
  dailyPnl: number; // Europe/Oslo today, realized only
  totalPnl: number; // all-time realized, excl reconciliation
  totalPnlPct: number | null; // vs startBalance
  unrealizedPnl: number;
  openTrades: number;
  state: Record<string, string>;
  online: boolean;
  error?: string;
}

async function getBotStatus(
  botId: BotId,
  balanceSnap: BalanceSnapshot | undefined,
): Promise<BotStatusResponse> {
  const meta = BOTS[botId];
  const db = DB_CONFIG[botId];

  const balanceFields = {
    balance: balanceSnap?.balance ?? null,
    equity: balanceSnap?.equity ?? null,
    balanceAsOf: balanceSnap?.asOf ?? null,
    balanceSource: balanceSnap?.source ?? null,
    balanceError: balanceSnap?.error,
  };

  try {
    const [priceRes, totalPnlRes, dailyPnlRes, openTradesRes, stateRes] = await Promise.all([
      db.queryFn(
        `SELECT mid, ${db.tickTsCol} AS ts FROM ticks ORDER BY ${db.tickTsCol} DESC LIMIT 1`,
      ),
      db.queryFn(
        "SELECT COALESCE(SUM(pnl), 0) as v FROM trades WHERE status='closed' AND strategy <> 'reconciliation'",
      ),
      db.queryFn(
        `SELECT COALESCE(SUM(pnl), 0) as v FROM trades
         WHERE status='closed' AND strategy <> 'reconciliation'
           AND (closed_at AT TIME ZONE 'Europe/Oslo')::date = (NOW() AT TIME ZONE 'Europe/Oslo')::date`,
      ),
      db.queryFn(
        `SELECT id, ${db.sideCol} as side, entry_price, ${db.qtyCol} as qty, pnl FROM trades WHERE status='open'`,
      ),
      db.queryFn('SELECT key, value FROM bot_state'),
    ]);

    const stateMap: Record<string, string> = {};
    stateRes.rows.forEach((r) => {
      stateMap[r.key as string] = r.value as string;
    });

    const currentPrice = priceRes.rows[0]?.mid ? parseFloat(priceRes.rows[0].mid as string) : null;
    const totalPnl = parseFloat((totalPnlRes.rows[0]?.v as string) || '0');
    const dailyPnl = parseFloat((dailyPnlRes.rows[0]?.v as string) || '0');

    let unrealizedPnl = 0;
    if (currentPrice) {
      for (const t of openTradesRes.rows) {
        const entry = parseFloat(t.entry_price as string);
        const qty = parseFloat((t.qty as string) || '0') || 0;
        const existingPnl = parseFloat((t.pnl as string) || '0') || 0;
        const isLong = (t.side as string) === db.longValue;
        const delta = (isLong ? currentPrice - entry : entry - currentPrice) * qty;
        unrealizedPnl += delta + existingPnl;
      }
    }

    const totalPnlPct =
      meta.startBalance && meta.startBalance > 0 ? (totalPnl / meta.startBalance) * 100 : null;

    return {
      bot: botId,
      name: meta.displayName,
      fullName: meta.fullName,
      exchange: meta.exchange,
      symbol: meta.symbol,
      currency: meta.currency,
      leverage: meta.leverage,
      virtualPortfolio: meta.virtualPortfolio,
      egressIp: meta.egressIp,
      status: stateMap['status'] || 'unknown',
      lastPrice: currentPrice,
      lastPriceTime: toUTC(priceRes.rows[0]?.ts),
      ...balanceFields,
      dailyPnl: Math.round(dailyPnl * 100) / 100,
      totalPnl: Math.round(totalPnl * 100) / 100,
      totalPnlPct: totalPnlPct !== null ? Math.round(totalPnlPct * 100) / 100 : null,
      unrealizedPnl: Math.round(unrealizedPnl * 100) / 100,
      openTrades: openTradesRes.rows.length,
      state: stateMap,
      online: true,
    };
  } catch (e) {
    return {
      bot: botId,
      name: meta.displayName,
      fullName: meta.fullName,
      exchange: meta.exchange,
      symbol: meta.symbol,
      currency: meta.currency,
      leverage: meta.leverage,
      virtualPortfolio: meta.virtualPortfolio,
      egressIp: meta.egressIp,
      status: 'error',
      lastPrice: null,
      lastPriceTime: null,
      ...balanceFields,
      dailyPnl: 0,
      totalPnl: 0,
      totalPnlPct: null,
      unrealizedPnl: 0,
      openTrades: 0,
      state: {},
      online: false,
      error: (e as Error).message,
    };
  }
}

export async function GET() {

  let balances: Record<BotId, BalanceSnapshot> | null = null;
  try {
    balances = await getAllBotBalances();
  } catch {
    balances = null;
  }

  const [goldbot, petyabot, vasjabot, efimbot] = await Promise.all([
    getBotStatus('goldbot', balances?.goldbot),
    getBotStatus('petyabot', balances?.petyabot),
    getBotStatus('vasjabot', balances?.vasjabot),
    getBotStatus('efimbot', balances?.efimbot),
  ]);

  return NextResponse.json({ bots: [goldbot, petyabot, vasjabot, efimbot] });
}
