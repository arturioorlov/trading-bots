'use client';
import { useState, useEffect, useCallback } from 'react';

interface LogEntry {
  ts: string;
  bot: string;
  source: string;
  level: string;
  msg: string;
  output?: string;
}

export default function LogsPage() {
  const [logs, setLogs] = useState<LogEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [botFilter, setBotFilter] = useState('all');
  const [expanded, setExpanded] = useState<Set<number>>(new Set());

  const fetchLogs = useCallback(async () => {
    try {
      const res = await fetch(`/api/logs?bot=${botFilter}&limit=200`);
      const data = await res.json();
      setLogs(data.logs || []);
    } catch { /* ignore */ }
    setLoading(false);
  }, [botFilter]);

  useEffect(() => { fetchLogs(); const i = setInterval(fetchLogs, 15000); return () => clearInterval(i); }, [fetchLogs]);

  const toggle = (idx: number) => {
    setExpanded(prev => { const n = new Set(prev); n.has(idx) ? n.delete(idx) : n.add(idx); return n; });
  };

  const levelColor = (l: string) => {
    if (l === 'ERROR') return 'text-red-400 bg-red-500/10 border-red-500/30';
    if (l === 'WARN') return 'text-yellow-400 bg-yellow-500/10 border-yellow-500/30';
    return 'text-zinc-400 bg-zinc-500/10 border-zinc-500/30';
  };

  const botColor = (b: string) => b === 'goldbot' ? 'text-amber-400' : b === 'petyabot' ? 'text-cyan-400' : b === 'vasjabot' ? 'text-purple-400' : 'text-pink-400';

  const botLabel = (b: string) => b === 'goldbot' ? 'GOLD' : b === 'petyabot' ? 'PETYA' : b === 'vasjabot' ? 'VASJA' : 'EFM';

  const timeAgo = (ts: string) => {
    if (!ts) return '';
    const diff = Date.now() - new Date(ts).getTime();
    const m = Math.floor(diff / 60000);
    if (m < 1) return 'just now';
    if (m < 60) return `${m}m ago`;
    const h = Math.floor(m / 60);
    if (h < 24) return `${h}h ago`;
    return `${Math.floor(h / 24)}d ago`;
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold text-white">Error Logs</h1>
          <p className="text-zinc-500 text-sm">Errors and warnings from both bots</p>
        </div>
        <div className="flex items-center gap-3">
          <select value={botFilter} onChange={e => setBotFilter(e.target.value)}
            className="bg-zinc-800 border border-zinc-700 text-zinc-300 rounded-lg px-3 py-2 text-sm focus:ring-emerald-500 focus:border-emerald-500">
            <option value="all">All Bots</option>
            <option value="goldbot">GoldBot</option>
            <option value="petyabot">PetyaBot</option>
            <option value="vasjabot">VasjaBot</option>
            <option value="efimbot">EfimBot</option>
          </select>
          <div className="flex items-center gap-2 text-xs text-zinc-500">
            <div className="w-2 h-2 rounded-full bg-emerald-500 animate-pulse" />
            Auto-refresh 15s
          </div>
        </div>
      </div>

      {loading ? (
        <div className="flex items-center justify-center h-40">
          <div className="w-8 h-8 border-2 border-emerald-500 border-t-transparent rounded-full animate-spin" />
        </div>
      ) : logs.length === 0 ? (
        <div className="rounded-xl border border-zinc-800 bg-zinc-900 p-8 text-center">
          <p className="text-emerald-400 text-lg font-medium">No errors found</p>
          <p className="text-zinc-500 text-sm mt-1">Everything is running smoothly</p>
        </div>
      ) : (
        <div className="space-y-2">
          {logs.map((log, i) => (
            <div key={i} className="rounded-lg border border-zinc-800 bg-zinc-900/80 hover:bg-zinc-900 transition-colors">
              <div className="flex items-start gap-3 p-3 cursor-pointer" onClick={() => log.output ? toggle(i) : null}>
                <span className={`inline-flex items-center px-2 py-0.5 rounded text-xs font-mono border ${levelColor(log.level)}`}>
                  {log.level}
                </span>
                <span className={`text-xs font-medium ${botColor(log.bot)} min-w-[70px]`}>
                  {botLabel(log.bot)}
                </span>
                <span className="text-xs text-zinc-500 font-mono min-w-[80px]">{log.source}</span>
                <p className="text-sm text-zinc-300 flex-1 font-mono break-all">{log.msg}</p>
                <span className="text-xs text-zinc-600 whitespace-nowrap">{timeAgo(log.ts)}</span>
                {log.output && (
                  <svg className={`w-4 h-4 text-zinc-500 transition-transform ${expanded.has(i) ? 'rotate-180' : ''}`}
                    fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M19 9l-7 7-7-7" />
                  </svg>
                )}
              </div>
              {expanded.has(i) && log.output && (
                <div className="px-3 pb-3">
                  <pre className="text-xs text-zinc-400 bg-zinc-950 rounded-lg p-3 overflow-x-auto whitespace-pre-wrap font-mono border border-zinc-800">
                    {log.output}
                  </pre>
                </div>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
