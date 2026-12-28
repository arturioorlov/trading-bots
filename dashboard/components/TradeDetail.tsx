'use client';

import { fmtMoney, fmtPnl, type Currency } from '@/lib/bots';

interface Trade {
  id: string;
  bot: string;
  currency: string;
  strategy: string;
  direction: string;
  entryPrice: number | null;
  exitPrice: number | null;
  size: number | null;
  origSize: number | null;
  slPrice: number | null;
  tpPrice: number | null;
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
}

function num(v: unknown): number | null {
  if (v === null || v === undefined) return null;
  const n = typeof v === 'number' ? v : parseFloat(String(v));
  return Number.isNaN(n) ? null : n;
}

function fmtPrice(p: number | null): string {
  if (p === null) return 'n/a';
  return p.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 4 });
}

function fmtDuration(ms: number | null): string {
  if (ms === null || ms < 0) return 'n/a';
  const s = Math.floor(ms / 1000);
  if (s < 60) return s + 's';
  const m = Math.floor(s / 60);
  if (m < 60) return m + 'm ' + (s % 60) + 's';
  const h = Math.floor(m / 60);
  return h + 'h ' + (m % 60) + 'm';
}

function fmtTs(iso: string | null): string {
  if (!iso) return 'n/a';
  const d = new Date(iso);
  return d.toLocaleString('en-US', {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  });
}

function Metric({ label, value, mono = false, color }: { label: string; value: React.ReactNode; mono?: boolean; color?: string }) {
  return (
    <div className="flex justify-between gap-4 py-1">
      <span className="text-xs text-zinc-500">{label}</span>
      <span className={'text-xs ' + (mono ? 'font-mono ' : '') + (color || 'text-zinc-300')}>{value}</span>
    </div>
  );
}

export default function TradeDetail({ trade }: { trade: Trade }) {
  const currency = trade.currency as Currency;
  const meta = trade.metadata || {};

  const atr = num(meta.atr) ?? num(meta.entry_atr);
  const rsi = num(meta.rsi);
  const ema20 = num(meta.ema20);
  const ema50 = num(meta.ema50);
  const fillAvgPrice = num(meta.fill_avg_price);
  const executedQty = num(meta.executed_qty);
  const commission = num(meta.commission);
  const rawProfit = num(meta.raw_profit);
  const reconciledAt = meta.reconciled_at as string | undefined;
  const reconcilerSource = meta.reconciler_source as string | undefined;
  const netPnl = trade.pnl;
  const netPct = trade.entryPrice && trade.size && netPnl !== null && trade.entryPrice > 0
    ? (netPnl / (trade.entryPrice * trade.size)) * 100
    : null;

  const hasExecutionDetail = fillAvgPrice !== null || executedQty !== null;
  const hasPnlBreakdown = commission !== null || rawProfit !== null;
  const hasIndicators = atr !== null || rsi !== null || ema20 !== null || ema50 !== null;

  const pnlColor = netPnl !== null && netPnl >= 0 ? 'text-emerald-400' : 'text-red-400';
  const commissionColor = commission !== null && commission < 0 ? 'text-red-400' : 'text-zinc-300';

  return (
    <div className="bg-zinc-950/60 border-l-2 border-emerald-500/40 px-6 py-4">
      <div className="grid grid-cols-1 md:grid-cols-3 gap-6">
        {/* Execution */}
        <div>
          <h4 className="text-xs font-semibold text-emerald-400 uppercase tracking-wider mb-2">Execution</h4>
          <Metric label="Entry" value={fmtPrice(trade.entryPrice)} mono />
          <Metric label="Exit" value={fmtPrice(trade.exitPrice)} mono />
          {fillAvgPrice !== null && <Metric label="Fill avg" value={fmtPrice(fillAvgPrice)} mono />}
          <Metric label="Opened" value={fmtTs(trade.openedAt)} />
          <Metric label="Closed" value={fmtTs(trade.closedAt)} />
          <Metric label="Duration" value={fmtDuration(trade.durationMs)} />
          <Metric label="Quantity" value={trade.size !== null ? trade.size.toFixed(4) : 'n/a'} mono />
          {trade.origSize !== null && trade.origSize !== trade.size && (
            <Metric label="Orig qty" value={trade.origSize.toFixed(4)} mono />
          )}
          {executedQty !== null && <Metric label="Executed" value={executedQty.toFixed(4)} mono />}
          {trade.orderId && (
            <Metric label="Order ID" value={<span className="text-[10px] break-all">{trade.orderId}</span>} />
          )}
          {trade.positionId && (
            <Metric label="Position" value={<span className="text-[10px] break-all">{trade.positionId}</span>} />
          )}
        </div>

        {/* P&L breakdown */}
        <div>
          <h4 className="text-xs font-semibold text-emerald-400 uppercase tracking-wider mb-2">P&amp;L Breakdown</h4>
          {hasPnlBreakdown ? (
            <>
              {rawProfit !== null && (
                <Metric label="Raw profit" value={fmtPnl(rawProfit, currency)} mono color={rawProfit >= 0 ? 'text-emerald-300' : 'text-red-300'} />
              )}
              {commission !== null && (
                <Metric label="Commission" value={fmtMoney(commission, currency)} mono color={commissionColor} />
              )}
            </>
          ) : (
            <Metric label="Raw/fee split" value={<span className="text-zinc-600 italic">pending reconciliation</span>} />
          )}
          <Metric label="Net PnL" value={<span className="font-semibold">{fmtPnl(netPnl, currency)}</span>} mono color={pnlColor} />
          {netPct !== null && (
            <Metric label="Net %" value={(netPct >= 0 ? '+' : '') + netPct.toFixed(3) + '%'} mono color={pnlColor} />
          )}
          <Metric label="Status" value={trade.status} />
          {reconciledAt && (
            <div className="mt-2 flex items-center gap-1 text-[10px] text-emerald-500">
              <span>✓ Reconciled</span>
              <span className="text-zinc-600">· {reconcilerSource || 'exchange'}</span>
            </div>
          )}
        </div>

        {/* Strategy snapshot */}
        <div>
          <h4 className="text-xs font-semibold text-emerald-400 uppercase tracking-wider mb-2">Strategy</h4>
          <Metric label="Strategy" value={trade.strategy || 'n/a'} />
          <Metric label="Direction" value={trade.direction} />
          <Metric label="SL" value={fmtPrice(trade.slPrice)} mono />
          {trade.tp1Price !== null && trade.tp2Price === null && trade.tp3Price === null ? (
            <Metric label="TP" value={fmtPrice(trade.tp1Price)} mono />
          ) : (
            <>
              {trade.tp1Price !== null && <Metric label="TP1" value={fmtPrice(trade.tp1Price)} mono />}
              {trade.tp2Price !== null && <Metric label="TP2" value={fmtPrice(trade.tp2Price)} mono />}
              {trade.tp3Price !== null && <Metric label="TP3" value={fmtPrice(trade.tp3Price)} mono />}
              {trade.tpStage !== null && <Metric label="TP stage" value={trade.tpStage} />}
            </>
          )}
          {hasIndicators && (
            <div className="mt-2 pt-2 border-t border-zinc-800/60">
              <p className="text-[10px] text-zinc-600 uppercase mb-1">Entry signal</p>
              {atr !== null && <Metric label="ATR" value={atr.toFixed(2)} mono />}
              {rsi !== null && <Metric label="RSI" value={rsi.toFixed(2)} mono />}
              {ema20 !== null && <Metric label="EMA20" value={ema20.toFixed(2)} mono />}
              {ema50 !== null && <Metric label="EMA50" value={ema50.toFixed(2)} mono />}
            </div>
          )}
        </div>
      </div>

      {/* Raw metadata (collapsed) */}
      {Object.keys(meta).length > 0 && (
        <details className="mt-4 border-t border-zinc-800/60 pt-2">
          <summary className="text-[10px] text-zinc-600 cursor-pointer hover:text-zinc-400">raw metadata JSON</summary>
          <pre className="text-[10px] text-zinc-500 mt-2 overflow-x-auto font-mono">
            {JSON.stringify(meta, null, 2)}
          </pre>
        </details>
      )}
    </div>
  );
}
