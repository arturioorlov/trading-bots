import { NextRequest, NextResponse } from 'next/server';
import { queryGoldbot, queryPetyabot, queryVasjabot, queryEfimbot } from '@/lib/db';

export const dynamic = 'force-dynamic';

export async function GET(request: NextRequest) {
  const { searchParams } = new URL(request.url);
  const bot = searchParams.get('bot') || 'goldbot';
  const limit = Math.min(parseInt(searchParams.get('limit') || '100'), 500);

  try {
    const queryFn = bot === 'petyabot' ? queryPetyabot : bot === 'vasjabot' ? queryVasjabot : bot === 'efimbot' ? queryEfimbot : queryGoldbot;
    const sql = bot === 'goldbot'
      ? `SELECT mid, tick_time as ts FROM ticks ORDER BY tick_time DESC LIMIT $1`
      : `SELECT mid, ts FROM ticks ORDER BY ts DESC LIMIT $1`;
    const result = await queryFn(sql, [limit]);
    const ticks = result.rows.reverse().map((r: { mid: string; ts: string }) => ({
      price: parseFloat(r.mid),
      ts: r.ts,
    }));
    return NextResponse.json({ ticks });
  } catch (e) {
    return NextResponse.json({ error: (e as Error).message }, { status: 500 });
  }
}
