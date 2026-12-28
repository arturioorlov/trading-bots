'use client';
import { useState, useEffect } from 'react';

interface BotConfig {
  raw: string;
  parsed: Record<string, Record<string, string | number | boolean>>;
}

const SECTION_LABELS: Record<string, string> = {
  saxo: 'Saxo Bank Connection',
  bingx: 'BingX Connection',
  breakout: 'Asian Range Breakout Strategy',
  scalper: 'EMA Pullback Scalper Strategy',
  risk: 'Risk Management',
  database: 'Database',
  general: 'General',
  position_manager: 'Position Manager (TP Ladder)',
  sessions: 'Trading Sessions',
};

const PARAM_LABELS: Record<string, string> = {
  range_start_utc: 'Range Start (UTC)',
  range_end_utc: 'Range End (UTC)',
  close_time_utc: 'Close Time (UTC)',
  sl_atr_multiplier: 'SL (ATR multiplier)',
  atr_period: 'ATR Period',
  min_range_pips: 'Min Range (pips)',
  max_range_pips: 'Max Range (pips)',
  max_trades_per_day: 'Max Trades/Day',
  risk_pct: 'Risk %',
  ema_fast: 'EMA Fast',
  ema_slow: 'EMA Slow',
  rsi_period: 'RSI Period',
  rsi_oversold: 'RSI Oversold',
  rsi_overbought: 'RSI Overbought',
  tp_rr_ratio: 'TP R:R Ratio',
  max_trades_per_session: 'Max Trades/Session',
  spread_max_pips: 'Max Spread (pips)',
  breakeven_at_rr: 'Breakeven at R:R',
  max_daily_loss_pct: 'Max Daily Loss %',
  max_drawdown_pct: 'Max Drawdown %',
  max_concurrent_positions: 'Max Concurrent Positions',
  max_position_oz: 'Max Position (oz)',
  max_position_size: 'Max Position Size',
  tp1_atr_mult: 'TP1 (ATR mult)',
  tp1_close_pct: 'TP1 Close %',
  tp2_atr_mult: 'TP2 (ATR mult)',
  tp2_close_pct: 'TP2 Close %',
  tp3_atr_mult: 'TP3 (ATR mult)',
  tp3_close_pct: 'TP3 Close %',
  virtual_balance: 'Virtual Balance',
  poll_interval_sec: 'Poll Interval (sec)',
  log_level: 'Log Level',
  timeframe: 'Timeframe',
  enabled: 'Enabled',
  symbol: 'Symbol',
  env: 'Environment',
  max_concurrent_pos: 'Max Concurrent Positions',
  london_start_utc: 'London Start (UTC)',
  london_end_utc: 'London End (UTC)',
  ny_start_utc: 'NY Start (UTC)',
  ny_end_utc: 'NY End (UTC)',
};

const HIDDEN_SECTIONS = ['database'];
const HIDDEN_PARAMS = ['client_id', 'client_secret', 'account_key', 'password', 'user', 'host', 'port', 'dbname', 'sslmode', 'base_url', 'ws_url', 'token_url', 'uic', 'asset_type', 'timeout_sec', 'recv_window'];

function ParamValue({ value }: { value: string | number | boolean }) {
  if (typeof value === 'boolean') {
    return <span className={value ? 'text-emerald-400' : 'text-red-400'}>{value ? 'ON' : 'OFF'}</span>;
  }
  if (typeof value === 'number') {
    return <span className="text-amber-300 font-mono">{value}</span>;
  }
  return <span className="text-zinc-300 font-mono">{String(value)}</span>;
}

function BotConfigCard({ name, label, config }: { name: string; label: string; config: BotConfig }) {
  const [showRaw, setShowRaw] = useState(false);
  const color = name === 'goldbot'
    ? 'from-amber-500 to-yellow-500'
    : name === 'petyabot'
    ? 'from-cyan-500 to-blue-500'
    : name === 'vasjabot'
    ? 'from-purple-500 to-violet-500'
    : 'from-pink-500 to-rose-500';

  const sections = Object.entries(config.parsed).filter(
    ([key]) => !HIDDEN_SECTIONS.includes(key)
  );

  return (
    <div className="rounded-xl border border-zinc-800 bg-zinc-900 overflow-hidden">
      <div className={`h-1 bg-gradient-to-r ${color}`} />
      <div className="p-4 sm:p-6 space-y-6">
        <div className="flex items-center justify-between">
          <h2 className="text-xl font-bold text-white">{label}</h2>
          <button onClick={() => setShowRaw(!showRaw)}
            className="text-xs text-zinc-500 hover:text-zinc-300 px-3 py-1 rounded-lg border border-zinc-700 hover:border-zinc-600 transition-colors">
            {showRaw ? 'Formatted' : 'Raw YAML'}
          </button>
        </div>

        {showRaw ? (
          <pre className="text-xs text-zinc-400 bg-zinc-950 rounded-lg p-4 overflow-x-auto font-mono border border-zinc-800 max-h-[600px] overflow-y-auto">
            {config.raw}
          </pre>
        ) : (
          <div className="space-y-5">
            {sections.map(([section, params]) => {
              const filteredParams = Object.entries(params).filter(
                ([key]) => !HIDDEN_PARAMS.includes(key)
              );
              if (filteredParams.length === 0) return null;
              return (
                <div key={section}>
                  <h3 className="text-sm font-semibold text-zinc-400 uppercase tracking-wider mb-3 flex items-center gap-2">
                    <div className={`w-1.5 h-1.5 rounded-full bg-gradient-to-r ${color}`} />
                    {SECTION_LABELS[section] || section}
                  </h3>
                  <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-2">
                    {filteredParams.map(([key, value]) => (
                      <div key={key} className="flex items-center justify-between rounded-lg bg-zinc-800/50 px-3 py-2 border border-zinc-800">
                        <span className="text-xs text-zinc-500">{PARAM_LABELS[key] || key}</span>
                        <ParamValue value={value} />
                      </div>
                    ))}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}

export default function SettingsPage() {
  const [configs, setConfigs] = useState<{ goldbot?: BotConfig; petyabot?: BotConfig; vasjabot?: BotConfig; efimbot?: BotConfig } | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    fetch('/api/config').then(r => r.json()).then(data => {
      setConfigs(data.configs);
      setLoading(false);
    }).catch(() => setLoading(false));
  }, []);

  if (loading) {
    return (
      <div className="flex items-center justify-center h-[60vh]">
        <div className="w-10 h-10 border-2 border-emerald-500 border-t-transparent rounded-full animate-spin" />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-bold text-white">Bot Settings</h1>
        <p className="text-zinc-500 text-sm">Strategy parameters, risk limits, and TP ladder configuration</p>
      </div>
      <div className="space-y-6">
        {configs?.goldbot && <BotConfigCard name="goldbot" label="GoldBot — T-7 Semen (Saxo XAU/USD)" config={configs.goldbot} />}
        {configs?.petyabot && <BotConfigCard name="petyabot" label="PetyaBot — Petya Zolotoy (BingX XAUT-USDT)" config={configs.petyabot} />}
        {configs?.vasjabot && <BotConfigCard name="vasjabot" label="VasjaBot — Vasja (BingX XAUT-USDT 10x)" config={configs.vasjabot} />}
        {configs?.efimbot && <BotConfigCard name="efimbot" label="EfimBot — Efim (BingX XAUT-USDT 20x)" config={configs.efimbot} />}
      </div>
    </div>
  );
}
