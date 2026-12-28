'use client';

import { useState, useEffect } from 'react';
import {
  AreaChart, Area, LineChart, Line, XAxis, YAxis, Tooltip, ResponsiveContainer, Legend,
} from 'recharts';

interface BotStatus {
  bot: string;
  name: string;
  exchange: string;
  symbol: string;
  leverage: number;
  virtualPortfolio: number | null;
  status: string;
  lastPrice: number | null;
  lastPriceTime: string | null;
  dailyPnl: number;
  unrealizedPnl?: number;
  totalPnl?: number;
  openTrades: number;
  online: boolean;
  error?: string;
  state: Record<string, string>;
}

interface Trade {
  id: string;
  bot: string;
  strategy: string;
  direction: string;
  entryPrice: number | null;
  exitPrice: number | null;
  size: number | null;
  slPrice: number | null;
  tpPrice: number | null;
  pnl: number | null;
  status: string;
  openedAt: string | null;
  closedAt: string | null;
  metadata: Record<string, unknown> | null;
}

interface HealthComponent {
  name: string;
  status: 'ok' | 'degraded' | 'down';
}

interface HealthData {
  components: HealthComponent[];
}

interface TickData {
  price: number;
  time: string;
}

interface BotStats {
  winRate: number;
  totalPnl: number;
  profitFactor: number;
  avgWin: number;
  avgLoss: number;
  totalTrades: number;
  bestTrade: number;
  worstTrade: number;
  drawdownPct?: number[];
  dailyPnl?: Array<{ date: string; pnl: number }>;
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

function timeAgo(dateStr: string | null): string {
  if (!dateStr) return '';
  const diff = Date.now() - new Date(dateStr).getTime();
  const secs = Math.floor(diff / 1000);
  if (secs < 60) return secs + 's ago';
  const mins = Math.floor(secs / 60);
  if (mins < 60) return mins + 'm ago';
  const hrs = Math.floor(mins / 60);
  if (hrs < 24) return hrs + 'h ago';
  return Math.floor(hrs / 24) + 'd ago';
}

/* ── Health Status Bar ── */
function HealthBar({ health }: { health: HealthData | null }) {
  if (!health || !health.components || health.components.length === 0) return null;

  const dotColor = (status: string) => {
    if (status === 'ok') return 'bg-emerald-400';
    if (status === 'degraded') return 'bg-amber-400';
    return 'bg-red-400';
  };

  return (
    <div className="flex items-center gap-4 px-4 py-2 rounded-lg bg-zinc-900/60 border border-zinc-800 text-xs text-zinc-400">
      {health.components.map((c) => (
        <span key={c.name} className="flex items-center gap-1.5">
          {c.name} <span className={'inline-block w-2 h-2 rounded-full ' + dotColor(c.status)} />
        </span>
      ))}
    </div>
  );
}

/* ── Sparkline ── */
function Sparkline({ data, color }: { data: TickData[]; color: string }) {
  if (!data || data.length === 0) return null;
  const chartData = data.map((t, i) => ({ i, p: t.price }));

  return (
    <div style={{ width: 150, height: 40 }}>
      <ResponsiveContainer width="100%" height="100%">
        <LineChart data={chartData}>
          <Line type="monotone" dataKey="p" stroke={color} strokeWidth={1.5} dot={false} />
        </LineChart>
      </ResponsiveContainer>
    </div>
  );
}

/* ── Bot Card (with sparkline) ── */
function BotCard({ bot, ticks }: { bot: BotStatus; ticks: TickData[] }) {
  const totalPnl = bot.totalPnl ?? bot.dailyPnl;
  const unrealized = bot.unrealizedPnl ?? 0;
  const pnlColor = totalPnl >= 0 ? 'text-emerald-400' : 'text-red-400';
  const pnlBg = totalPnl >= 0
    ? 'from-emerald-500/10 to-cyan-500/10 border-emerald-500/20'
    : 'from-red-500/10 to-orange-500/10 border-red-500/20';
  const sparkColor = bot.bot === 'goldbot' ? '#f59e0b' : bot.bot === 'petyabot' ? '#06b6d4' : bot.bot === 'vasjabot' ? '#a78bfa' : '#f472b6';

  return (
    <div className={'rounded-xl border bg-gradient-to-br p-5 transition-all duration-300 hover:scale-[1.01] ' + pnlBg}>
      <div className="flex items-center justify-between mb-4">
        <div>
          <h3 className="text-sm font-semibold text-zinc-300">{bot.name}</h3>
          <p className="text-xs text-zinc-500 mt-0.5">
            {bot.exchange} · {bot.symbol} · {bot.leverage}x
            {bot.virtualPortfolio && <span className="text-zinc-400"> · ${bot.virtualPortfolio >= 1000 ? `${(bot.virtualPortfolio / 1000).toFixed(0)}k` : bot.virtualPortfolio}</span>}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <div className={'w-2 h-2 rounded-full ' + (bot.online ? 'bg-emerald-400 animate-pulse-dot' : 'bg-red-400')} />
          <span className={'text-xs font-medium ' + (bot.online ? 'text-emerald-400' : 'text-red-400')}>
            {bot.online ? 'Online' : 'Offline'}
          </span>
        </div>
      </div>

      <div className="grid grid-cols-3 gap-4">
        <div>
          <p className="text-xs text-zinc-500 mb-1">Last Price</p>
          <div className="flex items-center gap-2">
            <p className="text-lg font-bold text-white animate-number">{formatPrice(bot.lastPrice)}</p>
            <Sparkline data={ticks} color={sparkColor} />
          </div>
          {bot.lastPriceTime && (
            <p className="text-xs text-zinc-600 mt-0.5">{timeAgo(bot.lastPriceTime)}</p>
          )}
        </div>
        <div>
          <p className="text-xs text-zinc-500 mb-1">Total PnL <span className="text-zinc-600">(realized + open)</span></p>
          <p className={'text-lg font-bold animate-number ' + pnlColor}>{formatPnl(totalPnl)}</p>
          {bot.openTrades > 0 && unrealized !== 0 && (
            <p className="text-xs text-zinc-500 mt-0.5">
              realized: <span className={bot.dailyPnl >= 0 ? 'text-emerald-500' : 'text-red-500'}>{formatPnl(bot.dailyPnl)}</span>
              {' · '}open: <span className={unrealized >= 0 ? 'text-emerald-500' : 'text-red-500'}>{formatPnl(unrealized)}</span>
            </p>
          )}
        </div>
        <div>
          <p className="text-xs text-zinc-500 mb-1">Open Trades</p>
          <p className="text-lg font-bold text-white">{bot.openTrades}</p>
        </div>
      </div>
    </div>
  );
}

/* ── Bot Comparison Table ── */
function BotComparison({ goldbot, petyabot, vasjabot, efimbot }: { goldbot: BotStats | null; petyabot: BotStats | null; vasjabot: BotStats | null; efimbot: BotStats | null }) {
  if (!goldbot || !petyabot || !vasjabot || !efimbot) return null;

  const rows: Array<{ label: string; gold: string; petya: string; vasja: string; efim: string; goldVal: number; petyaVal: number; vasjaVal: number; efimVal: number; higherIsBetter: boolean }> = [
    { label: 'Win Rate', gold: goldbot.winRate.toFixed(2) + '%', petya: petyabot.winRate.toFixed(2) + '%', vasja: vasjabot.winRate.toFixed(2) + '%', efim: efimbot.winRate.toFixed(2) + '%', goldVal: goldbot.winRate, petyaVal: petyabot.winRate, vasjaVal: vasjabot.winRate, efimVal: efimbot.winRate, higherIsBetter: true },
    { label: 'Total PnL', gold: formatPnl(goldbot.totalPnl), petya: formatPnl(petyabot.totalPnl), vasja: formatPnl(vasjabot.totalPnl), efim: formatPnl(efimbot.totalPnl), goldVal: goldbot.totalPnl, petyaVal: petyabot.totalPnl, vasjaVal: vasjabot.totalPnl, efimVal: efimbot.totalPnl, higherIsBetter: true },
    { label: 'Profit Factor', gold: goldbot.profitFactor.toFixed(2), petya: petyabot.profitFactor.toFixed(2), vasja: vasjabot.profitFactor.toFixed(2), efim: efimbot.profitFactor.toFixed(2), goldVal: goldbot.profitFactor, petyaVal: petyabot.profitFactor, vasjaVal: vasjabot.profitFactor, efimVal: efimbot.profitFactor, higherIsBetter: true },
    { label: 'Avg Win', gold: formatPnl(goldbot.avgWin), petya: formatPnl(petyabot.avgWin), vasja: formatPnl(vasjabot.avgWin), efim: formatPnl(efimbot.avgWin), goldVal: goldbot.avgWin, petyaVal: petyabot.avgWin, vasjaVal: vasjabot.avgWin, efimVal: efimbot.avgWin, higherIsBetter: true },
    { label: 'Avg Loss', gold: formatPnl(goldbot.avgLoss), petya: formatPnl(petyabot.avgLoss), vasja: formatPnl(vasjabot.avgLoss), efim: formatPnl(efimbot.avgLoss), goldVal: goldbot.avgLoss, petyaVal: petyabot.avgLoss, vasjaVal: vasjabot.avgLoss, efimVal: efimbot.avgLoss, higherIsBetter: true },
    { label: 'Total Trades', gold: String(goldbot.totalTrades), petya: String(petyabot.totalTrades), vasja: String(vasjabot.totalTrades), efim: String(efimbot.totalTrades), goldVal: goldbot.totalTrades, petyaVal: petyabot.totalTrades, vasjaVal: vasjabot.totalTrades, efimVal: efimbot.totalTrades, higherIsBetter: true },
    { label: 'Best Trade', gold: formatPnl(goldbot.bestTrade), petya: formatPnl(petyabot.bestTrade), vasja: formatPnl(vasjabot.bestTrade), efim: formatPnl(efimbot.bestTrade), goldVal: goldbot.bestTrade, petyaVal: petyabot.bestTrade, vasjaVal: vasjabot.bestTrade, efimVal: efimbot.bestTrade, higherIsBetter: true },
    { label: 'Worst Trade', gold: formatPnl(goldbot.worstTrade), petya: formatPnl(petyabot.worstTrade), vasja: formatPnl(vasjabot.worstTrade), efim: formatPnl(efimbot.worstTrade), goldVal: goldbot.worstTrade, petyaVal: petyabot.worstTrade, vasjaVal: vasjabot.worstTrade, efimVal: efimbot.worstTrade, higherIsBetter: true },
  ];

  const cellColor = (val: number, others: number[], higherIsBetter: boolean) => {
    const all = [val, ...others];
    const max = Math.max(...all);
    const min = Math.min(...all);
    if (max === min) return 'text-zinc-300';
    const best = higherIsBetter ? max : min;
    const worst = higherIsBetter ? min : max;
    if (val === best) return 'text-emerald-400';
    if (val === worst) return 'text-red-400';
    return 'text-zinc-300';
  };

  return (
    <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 overflow-hidden">
      <div className="px-5 py-4 border-b border-zinc-800">
        <h2 className="text-sm font-semibold text-white">Bot Comparison</h2>
      </div>
      <div className="overflow-x-auto">
        <table className="w-full text-left">
          <thead>
            <tr className="border-b border-zinc-800">
              <th className="py-2 px-4 text-xs font-medium text-zinc-500">Metric</th>
              <th className="py-2 px-4 text-xs font-medium text-amber-400">GoldBot</th>
              <th className="py-2 px-4 text-xs font-medium text-cyan-400">PetyaBot</th>
              <th className="py-2 px-4 text-xs font-medium text-purple-400">VasjaBot</th>
              <th className="py-2 px-4 text-xs font-medium text-pink-400">EfimBot</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.label} className="border-b border-zinc-800/50 hover:bg-zinc-800/30 transition-colors">
                <td className="py-2.5 px-4 text-sm text-zinc-400">{r.label}</td>
                <td className={'py-2.5 px-4 text-sm font-mono font-semibold ' + cellColor(r.goldVal, [r.petyaVal, r.vasjaVal, r.efimVal], r.higherIsBetter)}>{r.gold}</td>
                <td className={'py-2.5 px-4 text-sm font-mono font-semibold ' + cellColor(r.petyaVal, [r.goldVal, r.vasjaVal, r.efimVal], r.higherIsBetter)}>{r.petya}</td>
                <td className={'py-2.5 px-4 text-sm font-mono font-semibold ' + cellColor(r.vasjaVal, [r.goldVal, r.petyaVal, r.efimVal], r.higherIsBetter)}>{r.vasja}</td>
                <td className={'py-2.5 px-4 text-sm font-mono font-semibold ' + cellColor(r.efimVal, [r.goldVal, r.petyaVal, r.vasjaVal], r.higherIsBetter)}>{r.efim}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function TradeRow({ trade }: { trade: Trade }) {
  const isBuy = trade.direction === 'Buy';
  const dirColor = isBuy ? 'text-emerald-400' : 'text-red-400';
  const dirBg = isBuy ? 'bg-emerald-400/10' : 'bg-red-400/10';
  const pnlColor = (trade.pnl ?? 0) >= 0 ? 'text-emerald-400' : 'text-red-400';
  const botLabel = trade.bot === 'goldbot' ? 'GLD' : trade.bot === 'petyabot' ? 'PTY' : trade.bot === 'vasjabot' ? 'VSJ' : 'EFM';
  const botLabelColor = trade.bot === 'goldbot' ? 'text-amber-400' : trade.bot === 'petyabot' ? 'text-cyan-400' : trade.bot === 'vasjabot' ? 'text-purple-400' : 'text-pink-400';

  return (
    <tr className="border-b border-zinc-800/50 hover:bg-zinc-800/30 transition-colors">
      <td className="py-3 px-3">
        <span className={'text-xs font-medium px-2 py-0.5 rounded bg-zinc-800 ' + botLabelColor}>{botLabel}</span>
      </td>
      <td className="py-3 px-3">
        <span className={'text-xs font-semibold px-2 py-0.5 rounded ' + dirBg + ' ' + dirColor}>
          {trade.direction}
        </span>
      </td>
      <td className="py-3 px-3 text-sm text-zinc-300 font-mono">{formatPrice(trade.entryPrice)}</td>
      <td className="py-3 px-3 text-sm text-zinc-300 font-mono">{formatPrice(trade.exitPrice)}</td>
      <td className={'py-3 px-3 text-sm font-semibold font-mono ' + pnlColor}>{formatPnl(trade.pnl)}</td>
      <td className="py-3 px-3 text-xs text-zinc-500">{trade.strategy}</td>
      <td className="py-3 px-3 text-xs text-zinc-500">{timeAgo(trade.openedAt)}</td>
    </tr>
  );
}

export default function DashboardClient() {
  const [bots, setBots] = useState<BotStatus[]>([]);
  const [openTrades, setOpenTrades] = useState<Trade[]>([]);
  const [recentTrades, setRecentTrades] = useState<Trade[]>([]);
  const [pnlChart, setPnlChart] = useState<Array<{ date: string; goldbotCum: number; petyabotCum: number; vasjabotCum: number; efimbotCum: number }>>([]);
  const [drawdownChart, setDrawdownChart] = useState<Array<{ date: string; drawdown: number }>>([]);
  const [pnlRange, setPnlRange] = useState('30d');
  const [loading, setLoading] = useState(true);
  const [lastUpdate, setLastUpdate] = useState<Date | null>(null);
  const [health, setHealth] = useState<HealthData | null>(null);
  const [goldbotTicks, setGoldbotTicks] = useState<TickData[]>([]);
  const [petyabotTicks, setPetyabotTicks] = useState<TickData[]>([]);
  const [vasjabotTicks, setVasjabotTicks] = useState<TickData[]>([]);
  const [efimbotTicks, setEfimbotTicks] = useState<TickData[]>([]);
  const [goldbotStats, setGoldbotStats] = useState<BotStats | null>(null);
  const [petyabotStats, setPetyabotStats] = useState<BotStats | null>(null);
  const [vasjabotStats, setVasjabotStats] = useState<BotStats | null>(null);
  const [efimbotStats, setEfimbotStats] = useState<BotStats | null>(null);

  const fetchData = async () => {
    try {
      const [botsRes, openRes, recentRes, statsRes, healthRes, goldTicksRes, petyaTicksRes, vasjaTicksRes, efimTicksRes] = await Promise.all([
        fetch('/api/bots').then(r => r.json()),
        fetch('/api/trades?status=open&limit=20').then(r => r.json()),
        fetch('/api/trades?status=closed&limit=20').then(r => r.json()),
        fetch('/api/stats?days=' + ({ '1h': 1, '24h': 1, '48h': 2, '72h': 3, '7d': 7, '14d': 14, '30d': 30 }[pnlRange] || 30)).then(r => r.json()),
        fetch('/api/health').then(r => r.json()).catch(() => null),
        fetch('/api/ticks?bot=goldbot&limit=60').then(r => r.json()).catch(() => ({ ticks: [] })),
        fetch('/api/ticks?bot=petyabot&limit=60').then(r => r.json()).catch(() => ({ ticks: [] })),
        fetch('/api/ticks?bot=vasjabot&limit=60').then(r => r.json()).catch(() => ({ ticks: [] })),
        fetch('/api/ticks?bot=efimbot&limit=60').then(r => r.json()).catch(() => ({ ticks: [] })),
      ]);

      setBots(botsRes.bots || []);
      setOpenTrades(openRes.trades || []);
      setRecentTrades(recentRes.trades || []);
      setHealth(healthRes);
      setGoldbotTicks(goldTicksRes.ticks || []);
      setPetyabotTicks(petyaTicksRes.ticks || []);
      setVasjabotTicks(vasjaTicksRes.ticks || []);
      setEfimbotTicks(efimTicksRes.ticks || []);

      if (statsRes.stats?.goldbot) setGoldbotStats(statsRes.stats.goldbot);
      if (statsRes.stats?.petyabot) setPetyabotStats(statsRes.stats.petyabot);
      if (statsRes.stats?.vasjabot) setVasjabotStats(statsRes.stats.vasjabot);
      if (statsRes.stats?.efimbot) setEfimbotStats(statsRes.stats.efimbot);

      const goldDailyArr: Array<{ date: string; pnl: number }> = statsRes.stats?.goldbot?.dailyPnl || [];
      const petyaDailyArr: Array<{ date: string; pnl: number }> = statsRes.stats?.petyabot?.dailyPnl || [];
      const vasjaDailyArr: Array<{ date: string; pnl: number }> = statsRes.stats?.vasjabot?.dailyPnl || [];
      const efimDailyArr: Array<{ date: string; pnl: number }> = statsRes.stats?.efimbot?.dailyPnl || [];
      const allDates = [...new Set([
        ...goldDailyArr.map(d => d.date),
        ...petyaDailyArr.map(d => d.date),
        ...vasjaDailyArr.map(d => d.date),
        ...efimDailyArr.map(d => d.date),
      ])].sort();
      const goldMap = new Map(goldDailyArr.map(d => [d.date, d.pnl]));
      const petyaMap = new Map(petyaDailyArr.map(d => [d.date, d.pnl]));
      const vasjaMap = new Map(vasjaDailyArr.map(d => [d.date, d.pnl]));
      const efimMap = new Map(efimDailyArr.map(d => [d.date, d.pnl]));
      let goldCum = 0, petyaCum = 0, vasjaCum = 0, efimCum = 0;
      const merged = allDates.map(date => {
        goldCum += goldMap.get(date) ?? 0;
        petyaCum += petyaMap.get(date) ?? 0;
        vasjaCum += vasjaMap.get(date) ?? 0;
        efimCum += efimMap.get(date) ?? 0;
        return {
          date,
          goldbotCum: Math.round(goldCum * 100) / 100,
          petyabotCum: Math.round(petyaCum * 100) / 100,
          vasjabotCum: Math.round(vasjaCum * 100) / 100,
          efimbotCum: Math.round(efimCum * 100) / 100,
        };
      });
      setPnlChart(merged);

      const ddData: Array<{ date: string; drawdown: number }> = [];
      const goldDD = statsRes.stats?.goldbot?.drawdownPct || [];
      const petyaDD = statsRes.stats?.petyabot?.drawdownPct || [];
      const vasjaDD = statsRes.stats?.vasjabot?.drawdownPct || [];
      const efimDD = statsRes.stats?.efimbot?.drawdownPct || [];

      allDates.forEach((date, i) => {
        const gdd = goldDD[i] ?? 0;
        const pdd = petyaDD[i] ?? 0;
        const vdd = vasjaDD[i] ?? 0;
        const edd = efimDD[i] ?? 0;

        const combined = Math.min(gdd, pdd, vdd, edd);
        ddData.push({ date, drawdown: Math.round(combined * 100) / 100 });
      });
      setDrawdownChart(ddData);

      setLastUpdate(new Date());
    } catch (e) {
      console.error('Fetch error:', e);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchData();
    const interval = setInterval(fetchData, 5000);
    return () => clearInterval(interval);

  }, [pnlRange]);

  if (loading) {
    return (
      <div className="flex items-center justify-center h-[60vh]">
        <div className="flex flex-col items-center gap-4">
          <div className="w-10 h-10 border-2 border-emerald-500 border-t-transparent rounded-full animate-spin" />
          <p className="text-zinc-500 text-sm">Loading dashboard...</p>
        </div>
      </div>
    );
  }

  const ticksForBot = (botName: string): TickData[] => {
    if (botName === 'goldbot') return goldbotTicks;
    if (botName === 'petyabot') return petyabotTicks;
    if (botName === 'vasjabot') return vasjabotTicks;
    if (botName === 'efimbot') return efimbotTicks;
    return [];
  };

  return (
    <div className="space-y-6 animate-slide-up">
      {/* Health Status Bar removed — use Logs tab instead */}

      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-2xl font-bold text-white">Dashboard</h1>
          <p className="text-sm text-zinc-500 mt-1">Real-time trading overview</p>
        </div>
        {lastUpdate && (
          <p className="text-xs text-zinc-600">
            Updated {lastUpdate.toLocaleTimeString()}
          </p>
        )}
      </div>

      {/* Bot Cards with Sparklines */}
      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-2 xl:grid-cols-4 gap-4">
        {bots.map((bot) => (
          <BotCard
            key={bot.bot}
            bot={bot}
            ticks={ticksForBot(bot.bot)}
          />
        ))}
      </div>

      {openTrades.length > 0 && (
        <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 overflow-hidden">
          <div className="px-5 py-4 border-b border-zinc-800 flex items-center gap-2">
            <div className="w-2 h-2 rounded-full bg-amber-400 animate-pulse-dot" />
            <h2 className="text-sm font-semibold text-white">Open Positions ({openTrades.length})</h2>
          </div>
          <div className="overflow-x-auto">
            <table className="w-full text-left">
              <thead>
                <tr className="border-b border-zinc-800">
                  <th className="py-2 px-3 text-xs font-medium text-zinc-500">Bot</th>
                  <th className="py-2 px-3 text-xs font-medium text-zinc-500">Side</th>
                  <th className="py-2 px-3 text-xs font-medium text-zinc-500">Entry</th>
                  <th className="py-2 px-3 text-xs font-medium text-zinc-500">Exit</th>
                  <th className="py-2 px-3 text-xs font-medium text-zinc-500">PnL</th>
                  <th className="py-2 px-3 text-xs font-medium text-zinc-500">Strategy</th>
                  <th className="py-2 px-3 text-xs font-medium text-zinc-500">Opened</th>
                </tr>
              </thead>
              <tbody>
                {openTrades.map((trade) => (
                  <TradeRow key={trade.id} trade={trade} />
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Equity Curve + Drawdown */}
      {pnlChart.length > 0 && (
        <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 p-5">
          <div className="flex items-center justify-between mb-4">
            <h2 className="text-sm font-semibold text-white">Cumulative PnL</h2>
            <div className="flex gap-1">
              {['1h', '24h', '48h', '72h', '7d', '14d', '30d'].map(r => (
                <button key={r} onClick={() => setPnlRange(r)}
                  className={`px-2 py-1 rounded text-xs font-medium transition-colors ${pnlRange === r ? 'bg-emerald-500/20 text-emerald-400 border border-emerald-500/30' : 'text-zinc-500 hover:text-zinc-300 hover:bg-zinc-800'}`}>{r}</button>
              ))}
            </div>
          </div>
          {/* Equity Curve - 3 lines */}
          <div className="h-48">
            <ResponsiveContainer width="100%" height="100%">
              <LineChart data={pnlChart}>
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
                  tickFormatter={(v: number) => v.toFixed(0)}
                />
                <Tooltip
                  contentStyle={{
                    backgroundColor: '#18181b',
                    border: '1px solid #3f3f46',
                    borderRadius: '8px',
                    fontSize: '12px',
                  }}
                  labelStyle={{ color: '#a1a1aa' }}
                />
                <Legend
                  verticalAlign="top"
                  wrapperStyle={{ fontSize: '11px', paddingBottom: '8px' }}
                  formatter={(value: string) => <span style={{ color: '#a1a1aa' }}>{value}</span>}
                />
                <Line type="monotone" dataKey="goldbotCum" name="GoldBot" stroke="#f59e0b" strokeWidth={2} dot={false} />
                <Line type="monotone" dataKey="petyabotCum" name="PetyaBot" stroke="#06b6d4" strokeWidth={2} dot={false} />
                <Line type="monotone" dataKey="vasjabotCum" name="VasjaBot" stroke="#a78bfa" strokeWidth={2} dot={false} />
                <Line type="monotone" dataKey="efimbotCum" name="EfimBot" stroke="#f472b6" strokeWidth={2} dot={false} />
              </LineChart>
            </ResponsiveContainer>
          </div>
          {/* Drawdown Chart */}
          {drawdownChart.length > 0 && (
            <>
              <p className="text-xs text-zinc-500 mt-3 mb-1">Drawdown %</p>
              <div style={{ height: 80 }}>
                <ResponsiveContainer width="100%" height="100%">
                  <AreaChart data={drawdownChart}>
                    <defs>
                      <linearGradient id="ddGrad" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="5%" stopColor="#ef4444" stopOpacity={0.3} />
                        <stop offset="95%" stopColor="#ef4444" stopOpacity={0} />
                      </linearGradient>
                    </defs>
                    <XAxis dataKey="date" hide />
                    <YAxis
                      tick={{ fontSize: 9, fill: '#71717a' }}
                      axisLine={false}
                      tickLine={false}
                      tickFormatter={(v: number) => v.toFixed(1) + '%'}
                      domain={['dataMin', 0]}
                    />
                    <Tooltip
                      contentStyle={{
                        backgroundColor: '#18181b',
                        border: '1px solid #3f3f46',
                        borderRadius: '8px',
                        fontSize: '12px',
                      }}
                      labelStyle={{ color: '#a1a1aa' }}
                      itemStyle={{ color: '#ef4444' }}
                      formatter={(value: number) => [value.toFixed(2) + '%', 'Drawdown']}
                    />
                    <Area
                      type="monotone"
                      dataKey="drawdown"
                      stroke="#ef4444"
                      fill="url(#ddGrad)"
                      strokeWidth={1.5}
                    />
                  </AreaChart>
                </ResponsiveContainer>
              </div>
            </>
          )}
        </div>
      )}

      {/* Bot Comparison */}
      <BotComparison goldbot={goldbotStats} petyabot={petyabotStats} vasjabot={vasjabotStats} efimbot={efimbotStats} />

      {/* Recent Closed Trades */}
      <div className="rounded-xl border border-zinc-800 bg-zinc-900/50 overflow-hidden">
        <div className="px-5 py-4 border-b border-zinc-800">
          <h2 className="text-sm font-semibold text-white">Recent Closed Trades</h2>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left">
            <thead>
              <tr className="border-b border-zinc-800">
                <th className="py-2 px-3 text-xs font-medium text-zinc-500">Bot</th>
                <th className="py-2 px-3 text-xs font-medium text-zinc-500">Side</th>
                <th className="py-2 px-3 text-xs font-medium text-zinc-500">Entry</th>
                <th className="py-2 px-3 text-xs font-medium text-zinc-500">Exit</th>
                <th className="py-2 px-3 text-xs font-medium text-zinc-500">PnL</th>
                <th className="py-2 px-3 text-xs font-medium text-zinc-500">Strategy</th>
                <th className="py-2 px-3 text-xs font-medium text-zinc-500">Opened</th>
              </tr>
            </thead>
            <tbody>
              {recentTrades.length === 0 ? (
                <tr>
                  <td colSpan={7} className="py-8 text-center text-zinc-600 text-sm">No closed trades yet</td>
                </tr>
              ) : (
                recentTrades.map((trade) => (
                  <TradeRow key={trade.id} trade={trade} />
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
