import { NextRequest, NextResponse } from 'next/server';
import { queryGoldbot, queryPetyabot, queryVasjabot, queryEfimbot } from '@/lib/db';
import { BOTS, type BotId } from '@/lib/bots';
import { getAllBotBalances } from '@/lib/botBalance';

export const dynamic = 'force-dynamic';

export interface BotStats {
  bot: BotId;
  currency: string;

  totalTrades: number;
  wins: number;
  losses: number;
  winRate: number;
  totalPnl: number;        // net (includes fees)
  rawProfit: number;       // gross, before fees
  feesTotal: number;       // negative
  avgWin: number;
  avgLoss: number;
  profitFactor: number;
  bestTrade: number;
  worstTrade: number;
  avgDurationMin: number;  // per-trade, in minutes
  longestWinStreak: number;
  longestLossStreak: number;

  balanceNow: number | null;
  balanceThen: number | null; // computed = balanceNow - totalPnl
  balanceDelta: number | null;
  balanceDeltaPct: number | null;

  allTimeTotalPnl: number;
  allTimeTotalClosed: number;

  byStrategy: Record<string, { count: number; pnl: number; winRate: number }>;

  dailyPnl: Array<{ date: string; pnl: number; cumulative: number; drawdownPct: number; fees: number; trades: number }>;
}

interface TradeRow {
  pnl: number;
  commission: number;
  raw_profit: number;
  opened_at: Date | null;
  closed_at: Date | null;
  strategy: string | null;
}

async function computeStats(
  queryFn: typeof queryGoldbot,
  botId: BotId,
  days: number,
  balanceNow: number | null,
): Promise<BotStats> {
  const meta = BOTS[botId];
  const safeD = Math.max(1, Math.min(Math.floor(days), 365));
  const sinceClause = `closed_at >= NOW() - interval '${safeD} days'`;

  const [rangeRes, allRes, stratRes, dailyRes] = await Promise.all([

    queryFn(
      `SELECT pnl,
              COALESCE((metadata->>'commission')::numeric, 0) as commission,
              COALESCE((metadata->>'raw_profit')::numeric, pnl) as raw_profit,
              opened_at, closed_at, strategy
         FROM trades
         WHERE status='closed' AND pnl IS NOT NULL AND strategy <> 'reconciliation'
           AND ${sinceClause}
         ORDER BY closed_at ASC`,
    ),

    queryFn(
      "SELECT COALESCE(SUM(pnl), 0) as v, COUNT(*) as n FROM trades WHERE status='closed' AND strategy <> 'reconciliation'",
    ),
    queryFn(
      `SELECT strategy, COUNT(*) as count, SUM(pnl) as total_pnl, COUNT(*) FILTER (WHERE pnl > 0) as wins
         FROM trades
         WHERE status='closed' AND pnl IS NOT NULL AND strategy <> 'reconciliation'
           AND ${sinceClause}
         GROUP BY strategy`,
    ),
    queryFn(
      `SELECT DATE(closed_at) as trade_date,
              SUM(pnl) as daily_pnl,
              SUM(COALESCE((metadata->>'commission')::numeric, 0)) as daily_fees,
              COUNT(*) as n
         FROM trades
         WHERE status='closed' AND pnl IS NOT NULL AND strategy <> 'reconciliation'
           AND ${sinceClause}
         GROUP BY DATE(closed_at) ORDER BY trade_date`,
    ),
  ]);

  const trades: TradeRow[] = rangeRes.rows.map((r: Record<string, unknown>) => ({
    pnl: parseFloat(r.pnl as string) || 0,
    commission: parseFloat(r.commission as string) || 0,
    raw_profit: parseFloat(r.raw_profit as string) || 0,
    opened_at: r.opened_at as Date | null,
    closed_at: r.closed_at as Date | null,
    strategy: (r.strategy as string) || null,
  }));

  const pnls = trades.map((t) => t.pnl);
  const wins = pnls.filter((p) => p > 0);
  const losses = pnls.filter((p) => p < 0);
  const totalPnl = pnls.reduce((s, p) => s + p, 0);
  const rawProfit = trades.reduce((s, t) => s + t.raw_profit, 0);
  const feesTotal = trades.reduce((s, t) => s + t.commission, 0);
  const grossProfit = wins.reduce((s, p) => s + p, 0);
  const grossLoss = Math.abs(losses.reduce((s, p) => s + p, 0));

  const durations = trades
    .filter((t) => t.opened_at && t.closed_at)
    .map((t) => (new Date(t.closed_at as Date).getTime() - new Date(t.opened_at as Date).getTime()) / 60000);
  const avgDurationMin = durations.length > 0 ? durations.reduce((s, d) => s + d, 0) / durations.length : 0;

  let longestWin = 0;
  let longestLoss = 0;
  let curWin = 0;
  let curLoss = 0;
  for (const p of pnls) {
    if (p > 0) {
      curWin++;
      curLoss = 0;
      if (curWin > longestWin) longestWin = curWin;
    } else if (p < 0) {
      curLoss++;
      curWin = 0;
      if (curLoss > longestLoss) longestLoss = curLoss;
    }
  }

  const byStrategy: Record<string, { count: number; pnl: number; winRate: number }> = {};
  (stratRes.rows as Record<string, unknown>[]).forEach((r) => {
    const count = parseInt(r.count as string);
    byStrategy[(r.strategy as string) || 'unknown'] = {
      count,
      pnl: parseFloat(r.total_pnl as string),
      winRate: count > 0 ? (parseInt(r.wins as string) / count) * 100 : 0,
    };
  });

  let cumulative = 0;
  let peak = 0;
  const dailyPnl = (dailyRes.rows as Record<string, unknown>[]).map((r) => {
    const pnl = parseFloat(r.daily_pnl as string);
    const fees = parseFloat(r.daily_fees as string) || 0;
    const n = parseInt(r.n as string) || 0;
    cumulative += pnl;
    if (cumulative > peak) peak = cumulative;
    const drawdownPct = peak > 0 ? Math.round(((cumulative - peak) / peak) * 10000) / 100 : 0;
    const dateVal = r.trade_date instanceof Date
      ? r.trade_date.toISOString().slice(0, 10)
      : String(r.trade_date).slice(0, 10);
    return {
      date: dateVal,
      pnl: Math.round(pnl * 100) / 100,
      cumulative: Math.round(cumulative * 100) / 100,
      drawdownPct,
      fees: Math.round(fees * 100) / 100,
      trades: n,
    };
  });

  const allTimePnl = parseFloat((allRes.rows[0]?.v as string) || '0');
  const allTimeN = parseInt((allRes.rows[0]?.n as string) || '0');

  const balanceThen = balanceNow !== null ? balanceNow - totalPnl : null;
  const balanceDelta = balanceNow !== null && balanceThen !== null ? totalPnl : null;
  const balanceDeltaPct =
    balanceThen !== null && balanceThen !== 0 ? (totalPnl / balanceThen) * 100 : null;

  return {
    bot: botId,
    currency: meta.currency,
    totalTrades: pnls.length,
    wins: wins.length,
    losses: losses.length,
    winRate: pnls.length > 0 ? Math.round((wins.length / pnls.length) * 10000) / 100 : 0,
    totalPnl: Math.round(totalPnl * 100) / 100,
    rawProfit: Math.round(rawProfit * 100) / 100,
    feesTotal: Math.round(feesTotal * 100) / 100,
    avgWin: wins.length > 0 ? Math.round((grossProfit / wins.length) * 100) / 100 : 0,
    avgLoss: losses.length > 0 ? Math.round((grossLoss / losses.length) * -100) / 100 : 0,
    profitFactor:
      grossLoss > 0 ? Math.round((grossProfit / grossLoss) * 100) / 100 : grossProfit > 0 ? 999 : 0,
    bestTrade: pnls.length > 0 ? Math.round(Math.max(...pnls) * 100) / 100 : 0,
    worstTrade: pnls.length > 0 ? Math.round(Math.min(...pnls) * 100) / 100 : 0,
    avgDurationMin: Math.round(avgDurationMin),
    longestWinStreak: longestWin,
    longestLossStreak: longestLoss,
    balanceNow: balanceNow !== null ? Math.round(balanceNow * 100) / 100 : null,
    balanceThen: balanceThen !== null ? Math.round(balanceThen * 100) / 100 : null,
    balanceDelta: balanceDelta !== null ? Math.round(balanceDelta * 100) / 100 : null,
    balanceDeltaPct: balanceDeltaPct !== null ? Math.round(balanceDeltaPct * 100) / 100 : null,
    allTimeTotalPnl: Math.round(allTimePnl * 100) / 100,
    allTimeTotalClosed: allTimeN,
    byStrategy,
    dailyPnl,
  };
}





export interface SymbolBreakdownRow {
  symbol: string;
  trades: number;
  wins: number;
  losses: number;
  winRate: number;
  totalPnl: number;
  avgHoldHours: number;
}

export interface ClosedReasonRow {
  reason: string;        // 'tp1' | 'tp2' | 'tp3' | 'sl' | 'be' | 'trailing' | 'timeout' | 'manual' | 'unknown'
  count: number;
  totalPnl: number;
}

export interface SymbolGroupedStats {
  bot: BotId;
  days: number;
  bySymbol: SymbolBreakdownRow[];
  byClosedReason: ClosedReasonRow[];
}

async function computeSymbolBreakdown(
  queryFn: typeof queryEfimbot,
  botId: BotId,
  days: number,
): Promise<SymbolGroupedStats> {
  const safeD = Math.max(1, Math.min(Math.floor(days), 365));
  const sinceClause = `closed_at >= NOW() - interval '${safeD} days'`;

  const [bySymRes, byReasonRes] = await Promise.all([
    queryFn(
      `SELECT symbol,
              COUNT(*)::int                                         AS trades,
              COUNT(*) FILTER (WHERE pnl > 0)::int                  AS wins,
              COUNT(*) FILTER (WHERE pnl < 0)::int                  AS losses,
              COALESCE(SUM(pnl), 0)                                 AS total_pnl,
              COALESCE(AVG(EXTRACT(EPOCH FROM (closed_at - opened_at)) / 3600.0), 0) AS avg_hold_hours
         FROM trades
         WHERE status='closed' AND pnl IS NOT NULL
           AND symbol IS NOT NULL
           AND (strategy IS NULL OR strategy <> 'reconciliation')
           AND ${sinceClause}
         GROUP BY symbol
         ORDER BY total_pnl DESC`,
    ),
    queryFn(
      `SELECT COALESCE(closed_reason, 'unknown') AS reason,
              COUNT(*)::int                       AS count,
              COALESCE(SUM(pnl), 0)               AS total_pnl
         FROM trades
         WHERE status='closed' AND pnl IS NOT NULL
           AND (strategy IS NULL OR strategy <> 'reconciliation')
           AND ${sinceClause}
         GROUP BY COALESCE(closed_reason, 'unknown')
         ORDER BY count DESC`,
    ),
  ]);

  const bySymbol: SymbolBreakdownRow[] = (bySymRes.rows as Record<string, unknown>[]).map((r) => {
    const trades = parseInt((r.trades as string) ?? '0');
    const wins = parseInt((r.wins as string) ?? '0');
    const losses = parseInt((r.losses as string) ?? '0');
    const totalPnl = parseFloat((r.total_pnl as string) ?? '0');
    const avgHoldHours = parseFloat((r.avg_hold_hours as string) ?? '0');
    return {
      symbol: (r.symbol as string) || 'unknown',
      trades,
      wins,
      losses,
      winRate: trades > 0 ? Math.round((wins / trades) * 10000) / 100 : 0,
      totalPnl: Math.round(totalPnl * 100) / 100,
      avgHoldHours: Math.round(avgHoldHours * 100) / 100,
    };
  });

  const byClosedReason: ClosedReasonRow[] = (byReasonRes.rows as Record<string, unknown>[]).map((r) => ({
    reason: (r.reason as string) || 'unknown',
    count: parseInt((r.count as string) ?? '0'),
    totalPnl: Math.round((parseFloat((r.total_pnl as string) ?? '0')) * 100) / 100,
  }));

  return { bot: botId, days: safeD, bySymbol, byClosedReason };
}

export async function GET(request: NextRequest) {
  const { searchParams } = new URL(request.url);
  const days = parseInt(searchParams.get('days') || '7');
  const groupBy = (searchParams.get('group_by') || '').toLowerCase();
  const botParam = searchParams.get('bot') || '';



  if (groupBy === 'symbol') {
    if (botParam !== 'efimbot') {
      return NextResponse.json(
        { error: "group_by=symbol is only supported for bot=efimbot" },
        { status: 400 },
      );
    }
    try {
      const result = await computeSymbolBreakdown(queryEfimbot, 'efimbot', days);
      return NextResponse.json(result);
    } catch (e) {
      console.error('efimbot group_by=symbol error:', (e as Error).message);
      return NextResponse.json({ error: (e as Error).message }, { status: 500 });
    }
  }

  let balances: Record<BotId, number | null>;
  try {
    const snaps = await getAllBotBalances();
    balances = {
      goldbot: snaps.goldbot?.balance ?? null,
      petyabot: snaps.petyabot?.balance ?? null,
      vasjabot: snaps.vasjabot?.balance ?? null,
      efimbot: snaps.efimbot?.balance ?? null,
    };
  } catch {
    balances = { goldbot: null, petyabot: null, vasjabot: null, efimbot: null };
  }

  try {
    const [goldbot, petyabot, vasjabot, efimbot] = await Promise.all([
      computeStats(queryGoldbot, 'goldbot', days, balances.goldbot).catch((e) => {
        console.error('goldbot stats error:', (e as Error).message);
        return null;
      }),
      computeStats(queryPetyabot, 'petyabot', days, balances.petyabot).catch((e) => {
        console.error('petyabot stats error:', (e as Error).message);
        return null;
      }),
      computeStats(queryVasjabot, 'vasjabot', days, balances.vasjabot).catch((e) => {
        console.error('vasjabot stats error:', (e as Error).message);
        return null;
      }),
      computeStats(queryEfimbot, 'efimbot', days, balances.efimbot).catch((e) => {
        console.error('efimbot stats error:', (e as Error).message);
        return null;
      }),
    ]);

    return NextResponse.json({ days, stats: { goldbot, petyabot, vasjabot, efimbot } });
  } catch (e) {
    return NextResponse.json({ error: (e as Error).message }, { status: 500 });
  }
}
