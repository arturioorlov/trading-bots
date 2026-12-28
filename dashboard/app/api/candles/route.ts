import { NextRequest, NextResponse } from 'next/server';
import { queryGoldbot, queryPetyabot, queryVasjabot, queryEfimbot } from '@/lib/db';

export const dynamic = 'force-dynamic';

export async function GET(request: NextRequest) {
  const { searchParams } = new URL(request.url);
  const bot = searchParams.get('bot') || 'goldbot';
  const limit = Math.min(parseInt(searchParams.get('limit') || '100'), 500);

  try {
    let rows;
    if (bot === 'goldbot') {
      const res = await queryGoldbot(
        "SELECT candle_time as time, open_price as open, high_price as high, low_price as low, close_price as close, tick_count as volume FROM candles WHERE timeframe = 'M5' ORDER BY candle_time DESC LIMIT ",
        [limit]
      );
      rows = res.rows;
    } else if (bot === 'vasjabot') {
      const res = await queryVasjabot(
        'SELECT ts as time, open, high, low, close, tick_count as volume FROM candles ORDER BY ts DESC LIMIT ',
        [limit]
      );
      rows = res.rows;
    } else if (bot === 'efimbot') {
      const res = await queryEfimbot(
        'SELECT ts as time, open, high, low, close, tick_count as volume FROM candles ORDER BY ts DESC LIMIT ',
        [limit]
      );
      rows = res.rows;
    } else {
      const res = await queryPetyabot(
        'SELECT ts as time, open, high, low, close, tick_count as volume FROM candles ORDER BY ts DESC LIMIT ',
        [limit]
      );
      rows = res.rows;
    }

    const candles = rows
      .map((r: Record<string, unknown>) => ({
        time: r.time,
        open: parseFloat(r.open as string),
        high: parseFloat(r.high as string),
        low: parseFloat(r.low as string),
        close: parseFloat(r.close as string),
        volume: parseInt((r.volume as string) || '0'),
      }))
      .reverse();

    return NextResponse.json({ candles });
  } catch (e) {
    return NextResponse.json({ error: (e as Error).message }, { status: 500 });
  }
}
