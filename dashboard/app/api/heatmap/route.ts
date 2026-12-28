import { NextResponse } from 'next/server';
import { queryGoldbot, queryPetyabot, queryVasjabot, queryEfimbot } from '@/lib/db';

export const dynamic = 'force-dynamic';

interface HeatmapCell {
  dow: number;
  hour: number;
  pnl: number;
  cnt: number;
}

export async function GET() {
  const sql = `
    SELECT
      EXTRACT(DOW FROM closed_at)::int as dow,
      EXTRACT(HOUR FROM closed_at)::int as hour,
      SUM(pnl)::float as pnl,
      COUNT(*)::int as cnt
    FROM trades
    WHERE status = 'closed' AND pnl IS NOT NULL
    GROUP BY 1, 2
  `;

  try {
    const [goldRes, petyaRes, vasjaRes, efimRes] = await Promise.all([
      queryGoldbot(sql).catch((e) => { console.error('goldbot heatmap error:', e.message); return { rows: [] }; }),
      queryPetyabot(sql).catch((e) => { console.error('petyabot heatmap error:', e.message); return { rows: [] }; }),
      queryVasjabot(sql).catch((e) => { console.error('vasjabot heatmap error:', e.message); return { rows: [] }; }),
      queryEfimbot(sql).catch((e) => { console.error('efimbot heatmap error:', e.message); return { rows: [] }; }),
    ]);

    const merged = new Map<string, HeatmapCell>();

    const addRows = (rows: Array<{ dow: number; hour: number; pnl: number; cnt: number }>) => {
      for (const r of rows) {
        const key = `${r.dow}-${r.hour}`;
        const existing = merged.get(key);
        if (existing) {
          existing.pnl += r.pnl;
          existing.cnt += r.cnt;
        } else {
          merged.set(key, { dow: r.dow, hour: r.hour, pnl: r.pnl, cnt: r.cnt });
        }
      }
    };

    addRows(goldRes.rows);
    addRows(petyaRes.rows);
    addRows(vasjaRes.rows);
    addRows(efimRes.rows);

    const heatmap = Array.from(merged.values()).map((c) => ({
      dow: c.dow,
      hour: c.hour,
      pnl: Math.round(c.pnl * 100) / 100,
      cnt: c.cnt,
    }));

    return NextResponse.json({ heatmap });
  } catch (e) {
    return NextResponse.json({ error: (e as Error).message }, { status: 500 });
  }
}
