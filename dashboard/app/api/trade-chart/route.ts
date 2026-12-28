import { NextRequest, NextResponse } from 'next/server';
import { queryGoldbot, queryPetyabot, queryVasjabot, queryEfimbot } from '@/lib/db';
import type { BotId } from '@/lib/bots';

export const dynamic = 'force-dynamic';

interface Candle {
  ts: string; // ISO timestamp of candle start
  open: number;
  high: number;
  low: number;
  close: number;
}

/**
 * /api/trade-chart?bot=efimbot&from=ISO&to=ISO
 * Returns M5 candles in [from - padding, to + padding] window for the trade
 * detail view. Padding is 10 candles on each side. Clamped to 200 candles
 * max to keep payload small.
 */
export async function GET(req: NextRequest) {
  const { searchParams } = new URL(req.url);
  const bot = (searchParams.get('bot') || '') as BotId;
  const fromStr = searchParams.get('from');
  const toStr = searchParams.get('to');

  if (!bot || !fromStr) {
    return NextResponse.json({ error: 'bot and from required' }, { status: 400 });
  }
  const fromMs = new Date(fromStr).getTime();
  const toMs = toStr ? new Date(toStr).getTime() : Date.now();
  if (Number.isNaN(fromMs) || Number.isNaN(toMs)) {
    return NextResponse.json({ error: 'invalid timestamps' }, { status: 400 });
  }

  const PAD_MS = 50 * 60 * 1000;
  const paddedFrom = new Date(fromMs - PAD_MS).toISOString();
  const paddedTo = new Date(toMs + PAD_MS).toISOString();

  try {
    let rows: Candle[] = [];
    if (bot === 'goldbot') {

      const r = await queryGoldbot(
        `SELECT candle_time AS ts, open_price AS open, high_price AS high, low_price AS low, close_price AS close
         FROM candles
         WHERE timeframe='M5' AND candle_time BETWEEN $1 AND $2
         ORDER BY candle_time ASC
         LIMIT 200`,
        [paddedFrom, paddedTo],
      );
      rows = r.rows.map((row) => ({
        ts: row.ts instanceof Date ? row.ts.toISOString() : String(row.ts),
        open: parseFloat(row.open as string),
        high: parseFloat(row.high as string),
        low: parseFloat(row.low as string),
        close: parseFloat(row.close as string),
      }));
    } else {

      const queryFn =
        bot === 'petyabot' ? queryPetyabot : bot === 'vasjabot' ? queryVasjabot : queryEfimbot;
      const r = await queryFn(
        `SELECT ts, open, high, low, close
         FROM candles
         WHERE ts BETWEEN $1 AND $2
         ORDER BY ts ASC
         LIMIT 200`,
        [paddedFrom, paddedTo],
      );
      rows = r.rows.map((row) => ({
        ts: row.ts instanceof Date ? row.ts.toISOString() : String(row.ts),
        open: parseFloat(row.open as string),
        high: parseFloat(row.high as string),
        low: parseFloat(row.low as string),
        close: parseFloat(row.close as string),
      }));
    }
    return NextResponse.json({ candles: rows });
  } catch (e) {
    return NextResponse.json({ error: (e as Error).message, candles: [] }, { status: 500 });
  }
}
