'use client';

import { useState, useEffect, useCallback } from 'react';
import {
  BarChart, Bar, LineChart, Line, PieChart, Pie, Cell,
  AreaChart, Area,
  XAxis, YAxis, Tooltip, ResponsiveContainer, CartesianGrid, Legend,
} from 'recharts';
import { fmtMoney, fmtPnl, fmtPct, type Currency } from '@/lib/bots';

interface BotStats {
  bot: string;
  currency: Currency;
  totalTrades: number;
  wins: number;
  losses: number;
  winRate: number;
  totalPnl: number;
  rawProfit: number;
  feesTotal: number;
  avgWin: number;
  avgLoss: number;
  profitFactor: number;
  bestTrade: number;
  worstTrade: number;
  avgDurationMin: number;
  longestWinStreak: number;
  longestLossStreak: number;
  balanceNow: number | null;
  balanceThen: number | null;
  balanceDelta: number | null;
  balanceDeltaPct: number | null;
  allTimeTotalPnl: number;
  allTimeTotalClosed: number;
  byStrategy: Record<string, { count: number; pnl: number; winRate: number }>;
  dailyPnl: Array<{ date: string; pnl: number; cumulative: number; drawdownPct?: number; fees?: number; trades?: number }>;
}

function formatPnl(pnl: number): string {
  const sign = pnl >= 0 ? '+' : '';
  return sign + pnl.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
}

interface SymbolBreakdownRow {
  symbol: string;
  trades: number;
  wins: number;
  losses: number;
  winRate: number;
  totalPnl: number;
  avgHoldHours: number;
}
interface ClosedReasonRow {
  reason: string;
  count: number;
  totalPnl: number;
}
interface EfimSymbolStats {
  bot: 'efimbot';
  days: number;
  bySymbol: SymbolBreakdownRow[];
  byClosedReason: ClosedReasonRow[];
}

const REASON_COLORS: Record<string, string> = {
  tp1: '#10b981',
  tp2: '#10b981',
  tp3: '#10b981',
  sl: '#ef4444',
  trailing: '#3b82f6',
  timeout: '#f59e0b',
  be: '#a1a1aa',
  manual: '#71717a',
  unknown: '#52525b',
};

function EfimbotSymbolBreakdown({ data, ccy }: { data: EfimSymbolStats; ccy: Currency }) {
  if (data.bySymbol.length === 0 && data.byClosedReason.length === 0) {
    return (
      <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 p-6">
        <h3 className="text-sm font-semibold text-white mb-2">Per-symbol breakdown</h3>
        <p className="text-zinc-500 text-sm">No SHARK trades yet — table will populate once the strategy fires.</p>
      </div>
    );
  }
  return (
    <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
      <div className="lg:col-span-2 rounded-xl border border-zinc-800 bg-zinc-900/50 p-5">
        <h3 className="text-sm font-semibold text-white mb-4">Per-symbol breakdown ({data.days}d)</h3>
        {data.bySymbol.length === 0 ? (
          <p className="text-zinc-500 text-sm">No closed SHARK trades in range yet.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left">
              <thead>
                <tr className="border-b border-zinc-800">
                  <th className="py-2 px-3 text-xs font-medium text-zinc-500">Symbol</th>
                  <th className="py-2 px-3 text-xs font-medium text-zinc-500">Trades</th>
                  <th className="py-2 px-3 text-xs font-medium text-zinc-500">Win Rate</th>
                  <th className="py-2 px-3 text-xs font-medium text-zinc-500">Total PnL</th>
                  <th className="py-2 px-3 text-xs font-medium text-zinc-500">Avg Hold</th>
                </tr>
              </thead>
              <tbody>
                {data.bySymbol.map((s) => {
                  const pnlColor = s.totalPnl >= 0 ? 'text-emerald-400' : 'text-red-400';
                  const wrColor = s.winRate >= 50 ? 'text-emerald-400' : 'text-red-400';
                  const holdLabel = s.avgHoldHours >= 1
                    ? s.avgHoldHours.toFixed(1) + 'h'
                    : Math.round(s.avgHoldHours * 60) + 'm';
                  return (
                    <tr key={s.symbol} className="border-b border-zinc-800/50 hover:bg-zinc-800/30 transition-colors">
                      <td className="py-2 px-3 text-sm text-zinc-200 font-mono">{s.symbol}</td>
                      <td className="py-2 px-3 text-sm text-zinc-400">{s.trades} <span className="text-xs text-zinc-600">({s.wins}W/{s.losses}L)</span></td>
                      <td className={'py-2 px-3 text-sm ' + wrColor}>{s.winRate.toFixed(1)}%</td>
                      <td className={'py-2 px-3 text-sm font-mono font-semibold ' + pnlColor}>{fmtPnl(s.totalPnl, ccy)}</td>
                      <td className="py-2 px-3 text-sm text-zinc-400">{holdLabel}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>
      <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 p-5">
        <h3 className="text-sm font-semibold text-white mb-4">By closed reason</h3>
        {data.byClosedReason.length === 0 ? (
          <p className="text-zinc-500 text-sm">No closed trades.</p>
        ) : (
          <ul className="space-y-2">
            {data.byClosedReason.map((r) => {
              const color = REASON_COLORS[r.reason.toLowerCase()] || REASON_COLORS.unknown;
              const pnlColor = r.totalPnl >= 0 ? 'text-emerald-400' : 'text-red-400';
              return (
                <li key={r.reason} className="flex items-center justify-between gap-2 text-sm">
                  <span className="flex items-center gap-2">
                    <span className="w-2.5 h-2.5 rounded-full" style={{ backgroundColor: color }} />
                    <span className="text-zinc-300">{r.reason}</span>
                    <span className="text-zinc-500 text-xs">×{r.count}</span>
                  </span>
                  <span className={'font-mono text-xs ' + pnlColor}>{fmtPnl(r.totalPnl, ccy)}</span>
                </li>
              );
            })}
          </ul>
        )}
      </div>
    </div>
  );
}

function formatMoneyCcy(value: number, ccy: Currency, withSign = false): string {
  if (withSign) return fmtPnl(value, ccy);
  return fmtMoney(value, ccy);
}

function StatCard({ label, value, color }: { label: string; value: string; color?: string }) {
  return (
    <div className="rounded-lg border border-zinc-800 bg-zinc-900/80 p-4">
      <p className="text-xs text-zinc-500 mb-1">{label}</p>
      <p className={'text-xl font-bold ' + (color || 'text-white')}>{value}</p>
    </div>
  );
}

interface HeatmapCell {
  day: number;   // 0=Mon ... 6=Sun
  hour: number;  // 0-23
  pnl: number;
  count: number;
}

const COLORS = ['#10b981', '#ef4444', '#f59e0b', '#3b82f6', '#8b5cf6', '#ec4899'];

const HEATMAP_DAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];

function heatmapColor(pnl: number, maxAbs: number): string {
  if (maxAbs === 0 || pnl === 0) return '#27272a';
  const intensity = Math.min(Math.abs(pnl) / maxAbs, 1);
  if (pnl > 0) {

    const r = Math.round(0x27 + (0x10 - 0x27) * intensity);
    const g = Math.round(0x27 + (0xb9 - 0x27) * intensity);
    const b = Math.round(0x2a + (0x81 - 0x2a) * intensity);
    return `rgb(${r},${g},${b})`;
  } else {

    const r = Math.round(0x27 + (0xef - 0x27) * intensity);
    const g = Math.round(0x27 + (0x44 - 0x27) * intensity);
    const b = Math.round(0x2a + (0x44 - 0x2a) * intensity);
    return `rgb(${r},${g},${b})`;
  }
}

function HeatmapSection({ data }: { data: HeatmapCell[] }) {
  const grid: Record<string, HeatmapCell> = {};
  let maxAbs = 0;
  for (const cell of data) {
    grid[cell.day + '-' + cell.hour] = cell;
    if (Math.abs(cell.pnl) > maxAbs) maxAbs = Math.abs(cell.pnl);
  }

  return (
    <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 p-5">
      <h3 className="text-sm font-semibold text-white mb-4">P&L Heatmap (Hour &times; Day of Week)</h3>
      <div className="overflow-x-auto">
        <div style={{ display: 'grid', gridTemplateColumns: '48px repeat(24, 28px)', gap: '2px', minWidth: 'fit-content' }}>
          {/* Header row: hours */}
          <div />
          {Array.from({ length: 24 }, (_, h) => (
            <div
              key={'h-' + h}
              className="text-center text-[10px] text-zinc-500 font-mono"
              style={{ width: 28, height: 20, lineHeight: '20px' }}
            >
              {h.toString().padStart(2, '0')}
            </div>
          ))}

          {/* Data rows */}
          {HEATMAP_DAYS.map((dayLabel, dayIdx) => (
            <>
              <div
                key={'d-' + dayIdx}
                className="text-xs text-zinc-400 font-medium flex items-center"
                style={{ height: 28 }}
              >
                {dayLabel}
              </div>
              {Array.from({ length: 24 }, (_, h) => {
                const cell = grid[dayIdx + '-' + h];
                const pnl = cell ? cell.pnl : 0;
                const count = cell ? cell.count : 0;
                return (
                  <div
                    key={dayIdx + '-' + h}
                    title={count > 0 ? `${dayLabel} ${h}:00 UTC\nPnL: ${formatPnl(pnl)}\nTrades: ${count}` : `${dayLabel} ${h}:00 UTC\nNo trades`}
                    className="rounded-sm cursor-default transition-opacity hover:opacity-80"
                    style={{
                      width: 28,
                      height: 28,
                      backgroundColor: count > 0 ? heatmapColor(pnl, maxAbs) : '#27272a',
                    }}
                  />
                );
              })}
            </>
          ))}
        </div>
      </div>
      {/* Legend */}
      <div className="flex items-center gap-3 mt-3 text-[10px] text-zinc-500">
        <div className="flex items-center gap-1">
          <div className="w-3 h-3 rounded-sm" style={{ backgroundColor: '#ef4444' }} />
          <span>Loss</span>
        </div>
        <div className="flex items-center gap-1">
          <div className="w-3 h-3 rounded-sm" style={{ backgroundColor: '#27272a' }} />
          <span>No data</span>
        </div>
        <div className="flex items-center gap-1">
          <div className="w-3 h-3 rounded-sm" style={{ backgroundColor: '#10b981' }} />
          <span>Profit</span>
        </div>
      </div>
    </div>
  );
}

function BotStatsSection({ stats, name, rangeLabel }: { stats: BotStats | null; name: string; rangeLabel: string }) {
  if (!stats) {
    return (
      <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 p-6">
        <h2 className="text-lg font-semibold text-white mb-4">{name}</h2>
        <p className="text-zinc-500 text-sm">No data available</p>
      </div>
    );
  }

  const ccy = stats.currency;
  const pnlColor = stats.totalPnl >= 0 ? 'text-emerald-400' : 'text-red-400';
  const winRateColor = stats.winRate >= 50 ? 'text-emerald-400' : 'text-red-400';
  const deltaColor =
    stats.balanceDelta !== null
      ? stats.balanceDelta >= 0 ? 'text-emerald-400' : 'text-red-400'
      : 'text-zinc-400';

  const fmtDur = (m: number) => {
    if (m < 60) return m + 'm';
    const h = Math.floor(m / 60);
    const rem = m % 60;
    return h + 'h ' + rem + 'm';
  };

  const winLossData = [
    { name: 'Wins', value: stats.wins, color: '#10b981' },
    { name: 'Losses', value: stats.losses, color: '#ef4444' },
  ];

  const strategyData = Object.entries(stats.byStrategy).map(([name, data]) => ({
    name,
    count: data.count,
    pnl: data.pnl,
    winRate: Math.round(data.winRate),
  }));

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-baseline gap-3">
        <h2 className="text-lg font-semibold text-white">{name}</h2>
        <span className="text-xs text-zinc-500">{rangeLabel}</span>
      </div>

      {/* Balance delta hero */}
      {stats.balanceNow !== null && stats.balanceThen !== null && (
        <div className="rounded-xl border border-zinc-800 bg-gradient-to-br from-zinc-900/80 to-zinc-900/40 p-5">
          <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
            <div>
              <p className="text-xs text-zinc-500 mb-1">Balance then ({rangeLabel})</p>
              <p className="text-xl font-bold text-zinc-300">{formatMoneyCcy(stats.balanceThen, ccy)}</p>
            </div>
            <div>
              <p className="text-xs text-zinc-500 mb-1">Balance now</p>
              <p className="text-xl font-bold text-white">{formatMoneyCcy(stats.balanceNow, ccy)}</p>
            </div>
            <div>
              <p className="text-xs text-zinc-500 mb-1">Δ amount</p>
              <p className={'text-xl font-bold ' + deltaColor}>
                {stats.balanceDelta !== null ? fmtPnl(stats.balanceDelta, ccy) : '—'}
              </p>
            </div>
            <div>
              <p className="text-xs text-zinc-500 mb-1">Δ percent</p>
              <p className={'text-xl font-bold ' + deltaColor}>
                {stats.balanceDeltaPct !== null ? fmtPct(stats.balanceDeltaPct) : '—'}
              </p>
            </div>
          </div>
        </div>
      )}

      {/* Stats Grid */}
      <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-3">
        <StatCard label="Trades" value={stats.totalTrades.toString()} />
        <StatCard label="Win Rate" value={stats.winRate.toFixed(1) + '%'} color={winRateColor} />
        <StatCard label="Net PnL" value={fmtPnl(stats.totalPnl, ccy)} color={pnlColor} />
        <StatCard label="Raw profit" value={fmtPnl(stats.rawProfit, ccy)} color={stats.rawProfit >= 0 ? 'text-emerald-300' : 'text-red-300'} />
        <StatCard label="Fees" value={fmtMoney(stats.feesTotal, ccy)} color="text-amber-400" />
        <StatCard label="Profit Factor" value={stats.profitFactor === Infinity ? 'Inf' : stats.profitFactor.toFixed(2)} color="text-cyan-400" />
      </div>

      <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-6 gap-3">
        <StatCard label="Avg Win" value={fmtPnl(stats.avgWin, ccy)} color="text-emerald-400" />
        <StatCard label="Avg Loss" value={fmtPnl(stats.avgLoss, ccy)} color="text-red-400" />
        <StatCard label="Best Trade" value={fmtPnl(stats.bestTrade, ccy)} color="text-emerald-400" />
        <StatCard label="Worst Trade" value={fmtPnl(stats.worstTrade, ccy)} color="text-red-400" />
        <StatCard label="Avg Duration" value={fmtDur(stats.avgDurationMin)} />
        <StatCard label="Win/Loss Streak" value={stats.longestWinStreak + ' / ' + stats.longestLossStreak} color="text-zinc-300" />
      </div>

      <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
        {/* Daily PnL Bar Chart */}
        <div className="lg:col-span-2 rounded-xl border border-zinc-800 bg-zinc-900/50 p-5">
          <h3 className="text-sm font-semibold text-white mb-4">Daily PnL</h3>
          <div className="h-56">
            <ResponsiveContainer width="100%" height="100%">
              <BarChart data={stats.dailyPnl}>
                <CartesianGrid strokeDasharray="3 3" stroke="#27272a" />
                <XAxis
                  dataKey="date"
                  tick={{ fontSize: 10, fill: '#71717a' }}
                  axisLine={false}
                  tickLine={false}
                  tickFormatter={(v: string) => {
                    const d = new Date(v);
                    return (d.getMonth() + 1) + '/' + d.getDate();
                  }}
                />
                <YAxis tick={{ fontSize: 10, fill: '#71717a' }} axisLine={false} tickLine={false} />
                <Tooltip
                  contentStyle={{ backgroundColor: '#18181b', border: '1px solid #3f3f46', borderRadius: '8px', fontSize: '12px' }}
                  labelStyle={{ color: '#a1a1aa' }}
                />
                <Bar dataKey="pnl" radius={[4, 4, 0, 0]}>
                  {stats.dailyPnl.map((entry, index) => (
                    <Cell key={index} fill={entry.pnl >= 0 ? '#10b981' : '#ef4444'} />
                  ))}
                </Bar>
              </BarChart>
            </ResponsiveContainer>
          </div>
        </div>

        {/* Win Rate Donut */}
        <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 p-5">
          <h3 className="text-sm font-semibold text-white mb-4">Win / Loss</h3>
          <div className="h-56">
            <ResponsiveContainer width="100%" height="100%">
              <PieChart>
                <Pie
                  data={winLossData}
                  cx="50%"
                  cy="50%"
                  innerRadius={50}
                  outerRadius={80}
                  paddingAngle={4}
                  dataKey="value"
                >
                  {winLossData.map((entry, index) => (
                    <Cell key={index} fill={entry.color} />
                  ))}
                </Pie>
                <Tooltip
                  contentStyle={{ backgroundColor: '#18181b', border: '1px solid #3f3f46', borderRadius: '8px', fontSize: '12px' }}
                />
                <Legend
                  wrapperStyle={{ fontSize: '12px' }}
                  formatter={(value: string) => <span style={{ color: '#a1a1aa' }}>{value}</span>}
                />
              </PieChart>
            </ResponsiveContainer>
          </div>
        </div>
      </div>

      {/* Cumulative PnL Line Chart */}
      {stats.dailyPnl.length > 0 && (
        <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 p-5">
          <h3 className="text-sm font-semibold text-white mb-4">Cumulative PnL</h3>
          <div className="h-48">
            <ResponsiveContainer width="100%" height="100%">
              <LineChart data={stats.dailyPnl}>
                <CartesianGrid strokeDasharray="3 3" stroke="#27272a" />
                <XAxis
                  dataKey="date"
                  tick={{ fontSize: 10, fill: '#71717a' }}
                  axisLine={false}
                  tickLine={false}
                  tickFormatter={(v: string) => {
                    const d = new Date(v);
                    return (d.getMonth() + 1) + '/' + d.getDate();
                  }}
                />
                <YAxis tick={{ fontSize: 10, fill: '#71717a' }} axisLine={false} tickLine={false} />
                <Tooltip
                  contentStyle={{ backgroundColor: '#18181b', border: '1px solid #3f3f46', borderRadius: '8px', fontSize: '12px' }}
                  labelStyle={{ color: '#a1a1aa' }}
                />
                <Line type="monotone" dataKey="cumulative" stroke="#06b6d4" strokeWidth={2} dot={false} />
              </LineChart>
            </ResponsiveContainer>
          </div>
        </div>
      )}

      {/* Drawdown Chart */}
      {stats.dailyPnl.length > 0 && stats.dailyPnl.some(d => d.drawdownPct !== undefined) && (
        <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 p-5">
          <h3 className="text-sm font-semibold text-white mb-4">Max Drawdown</h3>
          <div className="h-[100px]">
            <ResponsiveContainer width="100%" height="100%">
              <AreaChart data={stats.dailyPnl}>
                <CartesianGrid strokeDasharray="3 3" stroke="#27272a" />
                <XAxis
                  dataKey="date"
                  tick={{ fontSize: 10, fill: '#71717a' }}
                  axisLine={false}
                  tickLine={false}
                  tickFormatter={(v: string) => {
                    const d = new Date(v);
                    return (d.getMonth() + 1) + '/' + d.getDate();
                  }}
                />
                <YAxis
                  tick={{ fontSize: 10, fill: '#71717a' }}
                  axisLine={false}
                  tickLine={false}
                  tickFormatter={(v: number) => v.toFixed(1) + '%'}
                  domain={['dataMin', 0]}
                />
                <Tooltip
                  contentStyle={{ backgroundColor: '#18181b', border: '1px solid #3f3f46', borderRadius: '8px', fontSize: '12px' }}
                  labelStyle={{ color: '#a1a1aa' }}
                  formatter={(value: number) => [value.toFixed(2) + '%', 'Drawdown']}
                />
                <Area
                  type="monotone"
                  dataKey="drawdownPct"
                  stroke="#ef4444"
                  fill="#ef4444"
                  fillOpacity={0.3}
                  strokeWidth={1.5}
                  dot={false}
                />
              </AreaChart>
            </ResponsiveContainer>
          </div>
        </div>
      )}

      {/* Strategy Breakdown */}
      {strategyData.length > 0 && (
        <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 p-5">
          <h3 className="text-sm font-semibold text-white mb-4">Strategy Breakdown</h3>
          <div className="overflow-x-auto">
            <table className="w-full text-left">
              <thead>
                <tr className="border-b border-zinc-800">
                  <th className="py-2 px-4 text-xs font-medium text-zinc-500">Strategy</th>
                  <th className="py-2 px-4 text-xs font-medium text-zinc-500">Trades</th>
                  <th className="py-2 px-4 text-xs font-medium text-zinc-500">Win Rate</th>
                  <th className="py-2 px-4 text-xs font-medium text-zinc-500">PnL</th>
                </tr>
              </thead>
              <tbody>
                {strategyData.map((s, i) => (
                  <tr key={s.name} className="border-b border-zinc-800/50 hover:bg-zinc-800/30 transition-colors">
                    <td className="py-3 px-4">
                      <div className="flex items-center gap-2">
                        <div className="w-3 h-3 rounded-full" style={{ backgroundColor: COLORS[i % COLORS.length] }} />
                        <span className="text-sm text-zinc-300">{s.name}</span>
                      </div>
                    </td>
                    <td className="py-3 px-4 text-sm text-zinc-400">{s.count}</td>
                    <td className="py-3 px-4">
                      <div className="flex items-center gap-2">
                        <div className="flex-1 h-1.5 bg-zinc-800 rounded-full max-w-[80px]">
                          <div
                            className="h-full rounded-full bg-emerald-500"
                            style={{ width: s.winRate + '%' }}
                          />
                        </div>
                        <span className="text-xs text-zinc-400">{s.winRate}%</span>
                      </div>
                    </td>
                    <td className={'py-3 px-4 text-sm font-semibold font-mono ' + (s.pnl >= 0 ? 'text-emerald-400' : 'text-red-400')}>
                      {fmtPnl(s.pnl, ccy)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </div>
  );
}

export default function AnalyticsPage() {
  const [stats, setStats] = useState<{ goldbot: BotStats | null; petyabot: BotStats | null; vasjabot: BotStats | null; efimbot: BotStats | null }>({ goldbot: null, petyabot: null, vasjabot: null, efimbot: null });
  const [heatmapData, setHeatmapData] = useState<HeatmapCell[]>([]);

  const [efimSymbolStats, setEfimSymbolStats] = useState<EfimSymbolStats | null>(null);
  const [loading, setLoading] = useState(true);
  const [days, setDays] = useState(7);

  const fetchStats = useCallback(async () => {
    try {
      const [statsRes, heatmapRes, efimSymRes] = await Promise.all([
        fetch('/api/stats?days=' + days),
        fetch('/api/heatmap?days=' + days),
        fetch('/api/stats?bot=efimbot&group_by=symbol&days=' + days),
      ]);
      const statsData = await statsRes.json();
      setStats(statsData.stats || { goldbot: null, petyabot: null, vasjabot: null, efimbot: null });
      if (heatmapRes.ok) {
        const heatmapJson = await heatmapRes.json();
        setHeatmapData(heatmapJson.cells || heatmapJson.data || []);
      }
      if (efimSymRes.ok) {
        const efimJson = await efimSymRes.json();
        if (Array.isArray(efimJson?.bySymbol) && Array.isArray(efimJson?.byClosedReason)) {
          setEfimSymbolStats(efimJson as EfimSymbolStats);
        } else {
          setEfimSymbolStats(null);
        }
      }
    } catch (e) {
      console.error('Fetch stats error:', e);
    } finally {
      setLoading(false);
    }
  }, [days]);

  useEffect(() => {
    fetchStats();
  }, [fetchStats]);

  const rangeLabel =
    days === 2 ? 'last 2 days' :
    days === 3 ? 'last 3 days' :
    days === 7 ? 'last 7 days' :
    days === 14 ? 'last 14 days' :
    days === 30 ? 'last 30 days' :
    days === 90 ? 'last 90 days' :
    days === 365 ? 'last year' : `last ${days} days`;

  if (loading) {
    return (
      <div className="flex items-center justify-center h-[60vh]">
        <div className="flex flex-col items-center gap-4">
          <div className="w-10 h-10 border-2 border-emerald-500 border-t-transparent rounded-full animate-spin" />
          <p className="text-zinc-500 text-sm">Loading analytics...</p>
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-8 animate-slide-up">
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold text-white">Analytics</h1>
          <p className="text-sm text-zinc-500 mt-1">Performance metrics and charts</p>
        </div>
        <select
          value={days}
          onChange={(e) => { setDays(parseInt(e.target.value)); setLoading(true); }}
          className="bg-zinc-800 border border-zinc-700 rounded-lg px-3 py-2 text-sm text-zinc-300 focus:outline-none focus:border-emerald-500"
        >
          <option value={2}>Last 2 days</option>
          <option value={3}>Last 3 days</option>
          <option value={7}>Last 7 days</option>
          <option value={14}>Last 14 days</option>
          <option value={30}>Last 30 days</option>
          <option value={90}>Last 90 days</option>
          <option value={365}>Last year</option>
        </select>
      </div>

      <BotStatsSection stats={stats.goldbot} name="GoldBot — Saxo XAU/EUR" rangeLabel={rangeLabel} />
      <BotStatsSection stats={stats.petyabot} name="PetyaBot — BingX XAUT-USDT 3x" rangeLabel={rangeLabel} />
      <BotStatsSection stats={stats.vasjabot} name="VasjaBot — BingX XAUT-USDT 10x" rangeLabel={rangeLabel} />
      <BotStatsSection stats={stats.efimbot} name="EfimBot — BingX SHARK Multi 20x" rangeLabel={rangeLabel} />

      {/* SHARK rebuild Task 36: per-symbol breakdown only for EfimBot */}
      {efimSymbolStats && (
        <EfimbotSymbolBreakdown data={efimSymbolStats} ccy={(stats.efimbot?.currency ?? 'USDT') as Currency} />
      )}

      {/* Heatmap */}
      {heatmapData.length > 0 && <HeatmapSection data={heatmapData} />}
    </div>
  );
}
