import { NextRequest, NextResponse } from 'next/server';
import { queryGoldbot, queryPetyabot, queryVasjabot, queryEfimbot } from '@/lib/db';
import { BOTS, type BotId } from '@/lib/bots';

export const dynamic = 'force-dynamic';

export interface UnifiedTrade {
  id: string;
  bot: BotId;
  symbol: string;          // SHARK rebuild: per-trade symbol (efimbot multi-symbol)
  currency: string;
  strategy: string;
  direction: string;
  entryPrice: number | null;
  exitPrice: number | null;
  size: number | null;
  origSize: number | null;
  slPrice: number | null;
  tpPrice: number | null;  // primary TP for legacy col
  tp1Price: number | null;
  tp2Price: number | null;
  tp3Price: number | null;
  tpStage: number | null;
  pnl: number | null;
  status: string;
  openedAt: string | null;
  closedAt: string | null;
  durationMs: number | null;
  orderId: string | null;
  positionId: string | null;
  metadata: Record<string, unknown> | null;

  entryOiDeltaPct: number | null;
  entryVolumeRatio: number | null;
  entryMomentumPct: number | null;
  riskPctUsed: number | null;
  closedReason: string | null;
  pnlRealizedBingx: number | null;
}

function toIso(v: unknown): string | null {
  if (!v) return null;
  if (v instanceof Date) return v.toISOString();
  return String(v);
}

function durationMs(opened: string | null, closed: string | null): number | null {
  if (!opened || !closed) return null;
  const o = new Date(opened).getTime();
  const c = new Date(closed).getTime();
  if (Number.isNaN(o) || Number.isNaN(c)) return null;
  return c - o;
}

function parseNum(v: unknown): number | null {
  if (v === null || v === undefined || v === '') return null;
  const n = parseFloat(v as string);
  return Number.isNaN(n) ? null : n;
}

function normalizeGoldbotTrade(row: Record<string, unknown>): UnifiedTrade {
  const openedAt = toIso(row.opened_at);
  const closedAt = toIso(row.closed_at);
  return {
    id: 'g-' + row.id,
    bot: 'goldbot',
    symbol: BOTS.goldbot.symbol,
    currency: BOTS.goldbot.currency,
    strategy: (row.strategy as string) || '',
    direction: (row.direction as string) || '',
    entryPrice: parseNum(row.entry_price),
    exitPrice: parseNum(row.exit_price),
    size: parseNum(row.amount),
    origSize: parseNum(row.amount),
    slPrice: parseNum(row.sl_price),
    tpPrice: parseNum(row.tp_price),
    tp1Price: parseNum(row.tp_price),
    tp2Price: null,
    tp3Price: null,
    tpStage: null,
    pnl: parseNum(row.pnl),
    status: (row.status as string) || '',
    openedAt,
    closedAt,
    durationMs: durationMs(openedAt, closedAt),
    orderId: (row.saxo_order_id as string) || null,
    positionId: (row.saxo_position_id as string) || null,
    metadata: (row.metadata as Record<string, unknown>) || null,
    entryOiDeltaPct: null,
    entryVolumeRatio: null,
    entryMomentumPct: null,
    riskPctUsed: null,
    closedReason: null,
    pnlRealizedBingx: null,
  };
}

function normalizeBingXTrade(botId: 'petyabot' | 'vasjabot' | 'efimbot', prefix: string, row: Record<string, unknown>): UnifiedTrade {
  const positionSide = (row.position_side as string) || '';
  const direction = positionSide === 'LONG' ? 'Buy' : positionSide === 'SHORT' ? 'Sell' : (row.side as string) || '';
  const openedAt = toIso(row.opened_at);
  const closedAt = toIso(row.closed_at);



  const rowSymbol = (row.symbol as string) || '';
  const symbol = rowSymbol || BOTS[botId].symbol;
  return {
    id: prefix + '-' + row.id,
    bot: botId,
    symbol,
    currency: BOTS[botId].currency,
    strategy: (row.strategy as string) || '',
    direction,
    entryPrice: parseNum(row.entry_price),
    exitPrice: parseNum(row.exit_price),
    size: parseNum(row.quantity),
    origSize: parseNum(row.orig_quantity) ?? parseNum(row.quantity),
    slPrice: parseNum(row.sl_price),
    tpPrice: parseNum(row.tp1_price),
    tp1Price: parseNum(row.tp1_price),
    tp2Price: parseNum(row.tp2_price),
    tp3Price: parseNum(row.tp3_price),
    tpStage: parseNum(row.tp_stage),
    pnl: parseNum(row.pnl),
    status: (row.status as string) || '',
    openedAt,
    closedAt,
    durationMs: durationMs(openedAt, closedAt),
    orderId: (row.order_id as string) || null,
    positionId: null,
    metadata: (row.metadata as Record<string, unknown>) || null,
    entryOiDeltaPct: parseNum(row.entry_oi_delta_pct),
    entryVolumeRatio: parseNum(row.entry_volume_ratio),
    entryMomentumPct: parseNum(row.entry_momentum_pct),
    riskPctUsed: parseNum(row.risk_pct_used),
    closedReason: (row.closed_reason as string) || null,
    pnlRealizedBingx: parseNum(row.pnl_realized_bingx),
  };
}

export async function GET(request: NextRequest) {
  const { searchParams } = new URL(request.url);
  const bot = searchParams.get('bot') || 'all';
  const status = searchParams.get('status') || 'all';
  const strategy = searchParams.get('strategy') || '';
  const symbol = (searchParams.get('symbol') || '').trim();
  const hideReconciliation = searchParams.get('hideReconciliation') !== 'false';
  const page = parseInt(searchParams.get('page') || '1');
  const limit = Math.min(parseInt(searchParams.get('limit') || '20'), 100);
  const offset = (page - 1) * limit;

  const trades: UnifiedTrade[] = [];
  let total = 0;



  const buildWhere = (botId: BotId) => {
    const conditions: string[] = [];
    const params: unknown[] = [];
    let idx = 1;

    if (status !== 'all') {
      conditions.push('status = $' + idx);
      params.push(status);
      idx++;
    }
    if (strategy) {
      conditions.push('strategy = $' + idx);
      params.push(strategy);
      idx++;
    }
    if (symbol && botId !== 'goldbot') {
      conditions.push('symbol = $' + idx);
      params.push(symbol);
      idx++;
    }
    if (hideReconciliation) {
      conditions.push("(strategy IS NULL OR strategy <> 'reconciliation')");
    }

    const where = conditions.length > 0 ? 'WHERE ' + conditions.join(' AND ') : '';
    return { where, params };
  };

  const runBot = async (
    botId: BotId,
    queryFn: (sql: string, params?: unknown[]) => Promise<{ rows: Record<string, unknown>[] }>,
    normalize: (row: Record<string, unknown>) => UnifiedTrade,
  ) => {



    if (symbol && botId === 'goldbot') {
      return;
    }
    try {
      const { where, params } = buildWhere(botId);
      const countRes = await queryFn('SELECT COUNT(*) as count FROM trades ' + where, params);
      const dataParams = [...params, limit, offset];
      const dataRes = await queryFn(
        'SELECT * FROM trades ' + where + ' ORDER BY COALESCE(opened_at, closed_at) DESC LIMIT $' + (params.length + 1) + ' OFFSET $' + (params.length + 2),
        dataParams,
      );
      total += parseInt(countRes.rows[0].count as string);
      trades.push(...dataRes.rows.map(normalize));
    } catch (e) {
      console.error(botId + ' trades error:', e);
    }
  };

  if (bot === 'goldbot' || bot === 'all') {
    await runBot('goldbot', queryGoldbot, normalizeGoldbotTrade);
  }
  if (bot === 'petyabot' || bot === 'all') {
    await runBot('petyabot', queryPetyabot, (r) => normalizeBingXTrade('petyabot', 'p', r));
  }
  if (bot === 'vasjabot' || bot === 'all') {
    await runBot('vasjabot', queryVasjabot, (r) => normalizeBingXTrade('vasjabot', 'v', r));
  }
  if (bot === 'efimbot' || bot === 'all') {
    await runBot('efimbot', queryEfimbot, (r) => normalizeBingXTrade('efimbot', 'e', r));
  }

  trades.sort((a, b) => {
    const aTime = a.openedAt || a.closedAt || '';
    const bTime = b.openedAt || b.closedAt || '';
    return bTime.localeCompare(aTime);
  });

  return NextResponse.json({
    trades: trades.slice(0, limit),
    total,
    page,
    limit,
    totalPages: Math.ceil(total / limit),
  });
}
