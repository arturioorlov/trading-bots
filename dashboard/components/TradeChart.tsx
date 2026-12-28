'use client';

import { useEffect, useState, useCallback } from 'react';

interface Candle {
  ts: string;
  open: number;
  high: number;
  low: number;
  close: number;
}

interface Props {
  bot: string;
  openedAt: string | null;
  closedAt: string | null;
  entry: number | null;
  exit: number | null;
  sl: number | null;
  tp1: number | null;
  tp2: number | null;
  tp3: number | null;
  direction: string; // 'Buy' | 'Sell'
  large?: boolean;
}

/**
 * SVG candlestick chart for a single trade. Shows OHLC candles with overlay
 * lines for entry, exit, SL and TP1/2/3. Entry and exit are marked with
 * colored dots at the correct candle position.
 *
 * Used in two modes: small preview inside TradeDetail, and large overlay
 * when user clicks the preview (handled by parent wrapper).
 */
export default function TradeChart({
  bot,
  openedAt,
  closedAt,
  entry,
  exit,
  sl,
  tp1,
  tp2,
  tp3,
  direction,
  large = false,
}: Props) {
  const [candles, setCandles] = useState<Candle[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!openedAt) return;
    const to = closedAt || new Date().toISOString();
    const params = new URLSearchParams({ bot, from: openedAt, to });
    fetch('/api/trade-chart?' + params.toString())
      .then((r) => r.json())
      .then((d) => {
        if (d.error) setError(d.error);
        else setCandles(d.candles || []);
      })
      .catch((e) => setError(String(e)));
  }, [bot, openedAt, closedAt]);

  const dims = large
    ? { w: 900, h: 500, pad: { l: 60, r: 80, t: 20, b: 40 } }
    : { w: 420, h: 240, pad: { l: 44, r: 52, t: 10, b: 22 } };

  if (error) {
    return (
      <div style={{ width: dims.w, height: dims.h }} className="flex items-center justify-center text-xs text-red-400 bg-zinc-950/60 rounded">
        chart error: {error}
      </div>
    );
  }
  if (!candles) {
    return (
      <div style={{ width: dims.w, height: dims.h }} className="flex items-center justify-center text-xs text-zinc-600 bg-zinc-950/60 rounded">
        loading chart…
      </div>
    );
  }
  if (candles.length === 0) {
    return (
      <div style={{ width: dims.w, height: dims.h }} className="flex items-center justify-center text-xs text-zinc-600 bg-zinc-950/60 rounded">
        no candle data in window
      </div>
    );
  }

  const plotW = dims.w - dims.pad.l - dims.pad.r;
  const plotH = dims.h - dims.pad.t - dims.pad.b;

  const overlayLines = [entry, exit, sl, tp1, tp2, tp3].filter(
    (v): v is number => v !== null && !Number.isNaN(v),
  );
  const allPrices = candles.flatMap((c) => [c.high, c.low]).concat(overlayLines);
  const minP = Math.min(...allPrices);
  const maxP = Math.max(...allPrices);
  const range = maxP - minP || 1;
  const padP = range * 0.05;
  const yMin = minP - padP;
  const yMax = maxP + padP;
  const yScale = (p: number) => dims.pad.t + ((yMax - p) / (yMax - yMin)) * plotH;

  const cw = plotW / candles.length;
  const candleW = Math.max(1, cw * 0.7);

  const openedMs = openedAt ? new Date(openedAt).getTime() : null;
  const closedMs = closedAt ? new Date(closedAt).getTime() : null;

  const findCandleIdx = (ms: number | null) => {
    if (ms === null) return -1;
    let best = -1;
    let bestDiff = Infinity;
    for (let i = 0; i < candles.length; i++) {
      const d = Math.abs(new Date(candles[i].ts).getTime() - ms);
      if (d < bestDiff) {
        bestDiff = d;
        best = i;
      }
    }
    return best;
  };
  const entryIdx = findCandleIdx(openedMs);
  const exitIdx = findCandleIdx(closedMs);

  const Line = ({ price, color, label, dashed }: { price: number | null; color: string; label: string; dashed?: boolean }) => {
    if (price === null || Number.isNaN(price)) return null;
    const y = yScale(price);
    return (
      <g>
        <line
          x1={dims.pad.l}
          x2={dims.w - dims.pad.r}
          y1={y}
          y2={y}
          stroke={color}
          strokeWidth={1}
          strokeDasharray={dashed ? '4 3' : undefined}
          opacity={0.8}
        />
        <text
          x={dims.w - dims.pad.r + 4}
          y={y + 3}
          fontSize={large ? 11 : 9}
          fill={color}
          fontFamily="monospace"
        >
          {label} {price.toFixed(2)}
        </text>
      </g>
    );
  };

  const fmtTime = (iso: string) => {
    const d = new Date(iso);
    return d.toLocaleTimeString('en-US', { hour: '2-digit', minute: '2-digit', hour12: false });
  };

  const xTicks = [0, Math.floor(candles.length / 2), candles.length - 1];

  return (
    <svg
      width={dims.w}
      height={dims.h}
      viewBox={`0 0 ${dims.w} ${dims.h}`}
      className="bg-zinc-950/60 rounded"
      style={{ maxWidth: '100%', height: 'auto' }}
    >
      {/* background grid */}
      <line
        x1={dims.pad.l}
        x2={dims.w - dims.pad.r}
        y1={dims.pad.t}
        y2={dims.pad.t}
        stroke="#27272a"
        strokeWidth={1}
      />
      <line
        x1={dims.pad.l}
        x2={dims.w - dims.pad.r}
        y1={dims.h - dims.pad.b}
        y2={dims.h - dims.pad.b}
        stroke="#27272a"
        strokeWidth={1}
      />
      <line
        x1={dims.pad.l}
        x2={dims.pad.l}
        y1={dims.pad.t}
        y2={dims.h - dims.pad.b}
        stroke="#27272a"
        strokeWidth={1}
      />

      {/* candles */}
      {candles.map((c, i) => {
        const x = dims.pad.l + i * cw + (cw - candleW) / 2;
        const cx = dims.pad.l + i * cw + cw / 2;
        const isBull = c.close >= c.open;
        const color = isBull ? '#10b981' : '#ef4444';
        const yOpen = yScale(c.open);
        const yClose = yScale(c.close);
        const yHigh = yScale(c.high);
        const yLow = yScale(c.low);
        const bodyTop = Math.min(yOpen, yClose);
        const bodyH = Math.max(1, Math.abs(yClose - yOpen));
        return (
          <g key={i}>
            {/* wick */}
            <line x1={cx} x2={cx} y1={yHigh} y2={yLow} stroke={color} strokeWidth={1} />
            {/* body */}
            <rect x={x} y={bodyTop} width={candleW} height={bodyH} fill={color} />
          </g>
        );
      })}

      {/* Overlay price lines */}
      <Line price={entry} color="#60a5fa" label="ENTRY" />
      <Line price={exit} color="#a1a1aa" label="EXIT" dashed />
      <Line price={sl} color="#ef4444" label="SL" dashed />
      <Line price={tp1} color="#10b981" label="TP1" dashed />
      <Line price={tp2} color="#10b981" label="TP2" dashed />
      <Line price={tp3} color="#10b981" label="TP3" dashed />

      {/* Entry/exit markers */}
      {entryIdx >= 0 && entry !== null && (
        <circle
          cx={dims.pad.l + entryIdx * cw + cw / 2}
          cy={yScale(entry)}
          r={large ? 6 : 4}
          fill="#60a5fa"
          stroke="#0c0a1e"
          strokeWidth={1.5}
        />
      )}
      {exitIdx >= 0 && exit !== null && (
        <circle
          cx={dims.pad.l + exitIdx * cw + cw / 2}
          cy={yScale(exit)}
          r={large ? 6 : 4}
          fill="#fbbf24"
          stroke="#0c0a1e"
          strokeWidth={1.5}
        />
      )}

      {/* Y axis labels */}
      {[yMin, (yMin + yMax) / 2, yMax].map((p, i) => (
        <text
          key={i}
          x={dims.pad.l - 4}
          y={yScale(p) + 3}
          fontSize={large ? 10 : 9}
          fill="#71717a"
          textAnchor="end"
          fontFamily="monospace"
        >
          {p.toFixed(1)}
        </text>
      ))}

      {/* X axis labels */}
      {xTicks.map((i, k) => (
        <text
          key={k}
          x={dims.pad.l + i * cw + cw / 2}
          y={dims.h - dims.pad.b + 14}
          fontSize={large ? 10 : 9}
          fill="#71717a"
          textAnchor="middle"
          fontFamily="monospace"
        >
          {fmtTime(candles[i].ts)}
        </text>
      ))}

      {/* direction label */}
      <text
        x={dims.pad.l + 6}
        y={dims.pad.t + 12}
        fontSize={large ? 12 : 10}
        fill={direction === 'Buy' ? '#10b981' : '#ef4444'}
        fontWeight="bold"
        fontFamily="monospace"
      >
        {direction === 'Buy' ? '▲ LONG' : '▼ SHORT'}
      </text>
    </svg>
  );
}

/**
 * Wrapper that shows a small preview, and on click opens a fullscreen
 * modal with a larger chart. Handles Esc to close.
 */
export function TradeChartExpandable(props: Omit<Props, 'large'>) {
  const [open, setOpen] = useState(false);

  const onClose = useCallback(() => setOpen(false), []);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOpen(false);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [open]);

  return (
    <>
      <div
        className="cursor-pointer hover:opacity-90 transition-opacity"
        onClick={(e) => {
          e.stopPropagation();
          setOpen(true);
        }}
        title="Click to expand"
      >
        <TradeChart {...props} />
      </div>

      {open && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 backdrop-blur-sm p-4"
          onClick={onClose}
        >
          <div
            className="bg-zinc-900 rounded-xl border border-zinc-700 p-4 max-w-[95vw] max-h-[95vh] overflow-auto"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center justify-between mb-3">
              <h3 className="text-sm font-semibold text-zinc-300">
                Trade chart — {props.bot} {props.direction === 'Buy' ? 'LONG' : 'SHORT'}
              </h3>
              <button
                onClick={onClose}
                className="text-zinc-500 hover:text-white text-xl leading-none px-2"
                aria-label="Close"
              >
                ×
              </button>
            </div>
            <TradeChart {...props} large />
            <p className="text-xs text-zinc-600 mt-2 text-center">Press Esc or click outside to close</p>
          </div>
        </div>
      )}
    </>
  );
}
