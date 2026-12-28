'use client';

import { useState, useEffect, useCallback } from 'react';
import TradeDetail from './TradeDetail';
import { EFIMBOT_WHITELIST } from '@/lib/bots';

interface Trade {
  id: string;
  bot: string;
  symbol: string;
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
  entryOiDeltaPct: number | null;
  entryVolumeRatio: number | null;
  entryMomentumPct: number | null;
  riskPctUsed: number | null;
  closedReason: string | null;
  pnlRealizedBingx: number | null;
}







function reasonBadgeClass(reason: string | null): string {
  if (!reason) return 'bg-zinc-800/60 text-zinc-500';
  const r = reason.toLowerCase();
  if (r === 'tp1' || r === 'tp2' || r === 'tp3') return 'bg-emerald-500/15 text-emerald-400';
  if (r === 'sl') return 'bg-red-500/15 text-red-400';
  if (r === 'trailing') return 'bg-blue-500/15 text-blue-400';
  if (r === 'timeout') return 'bg-orange-500/15 text-orange-400';
  if (r === 'be') return 'bg-zinc-700/60 text-zinc-300';
  return 'bg-zinc-800/60 text-zinc-500';
}

function formatPrice(price: number | null): string {
  if (price === null) return '---';
  return price.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}

function formatPnl(pnl: number | null): string {
  if (pnl === null) return '---';
  const sign = pnl >= 0 ? '+' : '';
  return sign + pnl.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}

function formatDate(dateStr: string | null): string {
  if (!dateStr) return '---';
  const d = new Date(dateStr);
  return d.toLocaleDateString('en-US', { month: 'short', day: 'numeric' }) + ' ' +
    d.toLocaleTimeString('en-US', { hour: '2-digit', minute: '2-digit' });
}

export default function TradesPage() {
  const [trades, setTrades] = useState<Trade[]>([]);
  const [loading, setLoading] = useState(true);
  const [botFilter, setBotFilter] = useState('all');
  const [statusFilter, setStatusFilter] = useState('all');
  const [strategyFilter, setStrategyFilter] = useState('');


  const [symbolFilter, setSymbolFilter] = useState('');
  const [hideReconciliation, setHideReconciliation] = useState(true);
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [page, setPage] = useState(1);
  const [totalPages, setTotalPages] = useState(1);
  const [total, setTotal] = useState(0);
  const limit = 25;

  const fetchTrades = useCallback(async () => {
    setLoading(true);
    try {
      const params = new URLSearchParams({
        bot: botFilter,
        status: statusFilter,
        page: page.toString(),
        limit: limit.toString(),
        hideReconciliation: hideReconciliation.toString(),
      });
      if (strategyFilter) params.set('strategy', strategyFilter);
      if (symbolFilter) params.set('symbol', symbolFilter);

      const res = await fetch('/api/trades?' + params.toString());
      const data = await res.json();
      setTrades(data.trades || []);
      setTotalPages(data.totalPages || 1);
      setTotal(data.total || 0);
    } catch (e) {
      console.error('Fetch trades error:', e);
    } finally {
      setLoading(false);
    }
  }, [botFilter, statusFilter, strategyFilter, symbolFilter, hideReconciliation, page]);

  useEffect(() => {
    fetchTrades();
  }, [fetchTrades]);

  useEffect(() => {
    setPage(1);
    setExpandedId(null);
  }, [botFilter, statusFilter, strategyFilter, symbolFilter, hideReconciliation]);

  const toggleExpand = (id: string) => {
    setExpandedId((prev) => (prev === id ? null : id));
  };

  const selectClass = 'bg-zinc-800 border border-zinc-700 rounded-lg px-3 py-2 text-sm text-zinc-300 focus:outline-none focus:border-emerald-500 transition-colors';

  const NUM_COLS = 15;

  return (
    <div className="space-y-6 animate-slide-up">
      <div>
        <h1 className="text-2xl font-bold text-white">Trades</h1>
        <p className="text-sm text-zinc-500 mt-1">Browse and filter all trades ({total} total) — click a row for details</p>
      </div>

      {/* Filters */}
      <div className="flex flex-wrap items-center gap-3">
        <select value={botFilter} onChange={(e) => setBotFilter(e.target.value)} className={selectClass}>
          <option value="all">All Bots</option>
          <option value="goldbot">GoldBot (Saxo)</option>
          <option value="petyabot">PetyaBot (BingX)</option>
          <option value="vasjabot">VasjaBot (BingX 10x)</option>
          <option value="efimbot">EfimBot (BingX 20x)</option>
        </select>
        <select value={statusFilter} onChange={(e) => setStatusFilter(e.target.value)} className={selectClass}>
          <option value="all">All Status</option>
          <option value="open">Open</option>
          <option value="closed">Closed</option>
        </select>
        <input
          type="text"
          placeholder="Strategy filter..."
          value={strategyFilter}
          onChange={(e) => setStrategyFilter(e.target.value)}
          className={selectClass + ' w-48'}
        />
        <select
          value={symbolFilter}
          onChange={(e) => setSymbolFilter(e.target.value)}
          className={selectClass}
          title="Symbol filter (efimbot multi-symbol)"
        >
          <option value="">All Symbols</option>
          {EFIMBOT_WHITELIST.map((s) => (
            <option key={s} value={s}>{s}</option>
          ))}
        </select>
        <label className="flex items-center gap-2 text-sm text-zinc-400 cursor-pointer select-none">
          <input
            type="checkbox"
            checked={hideReconciliation}
            onChange={(e) => setHideReconciliation(e.target.checked)}
            className="accent-emerald-500"
          />
          Hide reconciliation rows
        </label>
      </div>

      {/* Trades Table */}
      <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 overflow-hidden">
        <div className="overflow-x-auto">
          <table className="w-full text-left">
            <thead>
              <tr className="border-b border-zinc-800 bg-zinc-900">
                <th className="py-3 pl-3 pr-1 w-6"></th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500">Bot</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500">Symbol</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500">Side</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500 hidden md:table-cell">Strategy</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500">Entry</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500">Exit</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500 hidden md:table-cell">Size</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500 hidden md:table-cell">SL</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500 hidden md:table-cell">TP</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500">PnL</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500">Status</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500">Reason</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500 hidden lg:table-cell">Opened</th>
                <th className="py-3 px-4 text-xs font-medium text-zinc-500 hidden lg:table-cell">Closed</th>
              </tr>
            </thead>
            <tbody>
              {loading ? (
                <tr>
                  <td colSpan={NUM_COLS} className="py-12 text-center">
                    <div className="flex items-center justify-center gap-3">
                      <div className="w-5 h-5 border-2 border-emerald-500 border-t-transparent rounded-full animate-spin" />
                      <span className="text-zinc-500 text-sm">Loading trades...</span>
                    </div>
                  </td>
                </tr>
              ) : trades.length === 0 ? (
                <tr>
                  <td colSpan={NUM_COLS} className="py-12 text-center text-zinc-600 text-sm">No trades found</td>
                </tr>
              ) : (
                trades.map((trade) => {
                  const isBuy = trade.direction === 'Buy';
                  const dirColor = isBuy ? 'text-emerald-400' : 'text-red-400';
                  const dirBg = isBuy ? 'bg-emerald-400/10' : 'bg-red-400/10';
                  const pnlColor = (trade.pnl ?? 0) >= 0 ? 'text-emerald-400' : 'text-red-400';
                  const botLabel = trade.bot === 'goldbot' ? 'GLD' : trade.bot === 'petyabot' ? 'PTY' : trade.bot === 'vasjabot' ? 'VSJ' : 'EFM';
                  const botLabelColor = trade.bot === 'goldbot' ? 'text-amber-400' : trade.bot === 'petyabot' ? 'text-cyan-400' : trade.bot === 'vasjabot' ? 'text-purple-400' : 'text-pink-400';
                  const statusBg = trade.status === 'open' ? 'bg-amber-400/10 text-amber-400' : 'bg-zinc-700/50 text-zinc-400';
                  const isExpanded = expandedId === trade.id;

                  return (
                    <>
                      <tr
                        key={trade.id}
                        onClick={() => toggleExpand(trade.id)}
                        onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); toggleExpand(trade.id); } }}
                        tabIndex={0}
                        className={'border-b border-zinc-800/50 cursor-pointer transition-colors ' + (isExpanded ? 'bg-zinc-800/40' : 'hover:bg-zinc-800/30')}
                      >
                        <td className="py-3 pl-3 pr-1 text-zinc-500 text-xs select-none">
                          {isExpanded ? '▾' : '▸'}
                        </td>
                        <td className="py-3 px-4">
                          <span className={'text-xs font-medium px-2 py-0.5 rounded bg-zinc-800 ' + botLabelColor}>{botLabel}</span>
                        </td>
                        <td className="py-3 px-4 text-xs text-zinc-300 font-mono whitespace-nowrap">{trade.symbol || '---'}</td>
                        <td className="py-3 px-4">
                          <span className={'text-xs font-semibold px-2 py-0.5 rounded ' + dirBg + ' ' + dirColor}>{trade.direction}</span>
                        </td>
                        <td className="py-3 px-4 text-xs text-zinc-400 hidden md:table-cell">{trade.strategy || '---'}</td>
                        <td className="py-3 px-4 text-sm text-zinc-300 font-mono">{formatPrice(trade.entryPrice)}</td>
                        <td className="py-3 px-4 text-sm text-zinc-300 font-mono">{formatPrice(trade.exitPrice)}</td>
                        <td className="py-3 px-4 text-sm text-zinc-400 font-mono hidden md:table-cell">{trade.size?.toFixed(4) ?? '---'}</td>
                        <td className="py-3 px-4 text-sm text-zinc-500 font-mono hidden md:table-cell">{formatPrice(trade.slPrice)}</td>
                        <td className="py-3 px-4 text-sm text-zinc-500 font-mono hidden md:table-cell">{formatPrice(trade.tpPrice)}</td>
                        <td className={'py-3 px-4 text-sm font-semibold font-mono ' + pnlColor}>{formatPnl(trade.pnl)}</td>
                        <td className="py-3 px-4">
                          <span className={'text-xs font-medium px-2 py-0.5 rounded ' + statusBg}>{trade.status}</span>
                        </td>
                        <td className="py-3 px-4">
                          {trade.closedReason ? (
                            <span className={'text-xs font-medium px-2 py-0.5 rounded ' + reasonBadgeClass(trade.closedReason)}>{trade.closedReason}</span>
                          ) : (
                            <span className="text-xs text-zinc-600">—</span>
                          )}
                        </td>
                        <td className="py-3 px-4 text-xs text-zinc-500 hidden lg:table-cell">{formatDate(trade.openedAt)}</td>
                        <td className="py-3 px-4 text-xs text-zinc-500 hidden lg:table-cell">{formatDate(trade.closedAt)}</td>
                      </tr>
                      {isExpanded && (
                        <tr key={trade.id + '-detail'} className="border-b border-zinc-800/50">
                          <td colSpan={NUM_COLS} className="p-0">
                            <TradeDetail trade={trade} />
                          </td>
                        </tr>
                      )}
                    </>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      </div>

      {/* Pagination */}
      {totalPages > 1 && (
        <div className="flex items-center justify-between">
          <p className="text-sm text-zinc-500">
            Page {page} of {totalPages}
          </p>
          <div className="flex gap-2">
            <button
              onClick={() => setPage(p => Math.max(1, p - 1))}
              disabled={page === 1}
              className="px-4 py-2 rounded-lg text-sm font-medium bg-zinc-800 text-zinc-300 hover:bg-zinc-700 disabled:opacity-40 disabled:cursor-not-allowed transition-colors"
            >
              Previous
            </button>
            <button
              onClick={() => setPage(p => Math.min(totalPages, p + 1))}
              disabled={page === totalPages}
              className="px-4 py-2 rounded-lg text-sm font-medium bg-zinc-800 text-zinc-300 hover:bg-zinc-700 disabled:opacity-40 disabled:cursor-not-allowed transition-colors"
            >
              Next
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
