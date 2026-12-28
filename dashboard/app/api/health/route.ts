import { NextResponse } from 'next/server';
import { queryGoldbot, queryPetyabot, queryVasjabot, queryEfimbot } from '@/lib/db';

export const dynamic = 'force-dynamic';

interface HealthComponent {
  name: string;
  status: 'ok' | 'warning' | 'error';
  detail: string;
}

async function checkBot(
  queryFn: typeof queryGoldbot,
  botName: string
): Promise<HealthComponent[]> {
  const components: HealthComponent[] = [];

  try {
    const stateRes = await queryFn("SELECT value as status, updated_at FROM bot_state WHERE key='status'");
    if (stateRes.rows.length === 0) {
      components.push({ name: `${botName}_state`, status: 'warning', detail: 'No bot_state rows found' });
    } else {
      const row = stateRes.rows[0];
      const updatedAt = new Date(row.updated_at);
      const ageMinutes = (Date.now() - updatedAt.getTime()) / 60000;
      if (ageMinutes > 10) {
        components.push({ name: `${botName}_state`, status: 'warning', detail: `Last update ${Math.round(ageMinutes)}m ago, status: ${row.status}` });
      } else {
        components.push({ name: `${botName}_state`, status: 'ok', detail: `Status: ${row.status}, updated ${Math.round(ageMinutes)}m ago` });
      }
    }
  } catch (e) {
    components.push({ name: `${botName}_state`, status: 'error', detail: (e as Error).message });
  }

  try {
    const tickSql = botName === 'goldbot'
      ? 'SELECT tick_time as ts FROM ticks ORDER BY tick_time DESC LIMIT 1'
      : 'SELECT ts FROM ticks ORDER BY ts DESC LIMIT 1';
    const tickRes = await queryFn(tickSql);
    if (tickRes.rows.length === 0) {
      components.push({ name: `${botName}_ticks`, status: 'warning', detail: 'No ticks found' });
    } else {
      const lastTick = new Date(tickRes.rows[0].ts);
      const ageMinutes = (Date.now() - lastTick.getTime()) / 60000;
      if (ageMinutes > 5) {
        components.push({ name: `${botName}_ticks`, status: 'warning', detail: `Last tick ${Math.round(ageMinutes)}m ago` });
      } else {
        components.push({ name: `${botName}_ticks`, status: 'ok', detail: `Last tick ${Math.round(ageMinutes)}m ago` });
      }
    }
  } catch (e) {
    components.push({ name: `${botName}_ticks`, status: 'error', detail: (e as Error).message });
  }

  return components;
}

async function checkSaxoToken(): Promise<HealthComponent> {
  try {
    const res = await queryGoldbot('SELECT expires_at as token_expiry FROM saxo_token WHERE id=1');
    if (res.rows.length === 0) {
      return { name: 'saxo_token', status: 'warning', detail: 'No token found' };
    }
    const expiry = new Date(res.rows[0].token_expiry);
    const hoursLeft = (expiry.getTime() - Date.now()) / 3600000;
    if (hoursLeft < 0) {
      return { name: 'saxo_token', status: 'error', detail: `Token expired ${Math.round(-hoursLeft)}h ago` };
    } else if (hoursLeft < 2) {
      return { name: 'saxo_token', status: 'warning', detail: `Token expires in ${Math.round(hoursLeft * 60)}m` };
    }
    return { name: 'saxo_token', status: 'ok', detail: `Token expires in ${Math.round(hoursLeft)}h` };
  } catch (e) {
    return { name: 'saxo_token', status: 'error', detail: (e as Error).message };
  }
}

export async function GET() {
  try {
    const [goldbotComponents, petyabotComponents, vasjabotComponents, efimbotComponents, saxoToken] = await Promise.all([
      checkBot(queryGoldbot, 'goldbot').catch(() => [{ name: 'goldbot_db', status: 'error' as const, detail: 'DB connection failed' }]),
      checkBot(queryPetyabot, 'petyabot').catch(() => [{ name: 'petyabot_db', status: 'error' as const, detail: 'DB connection failed' }]),
      checkBot(queryVasjabot, 'vasjabot').catch(() => [{ name: 'vasjabot_db', status: 'error' as const, detail: 'DB connection failed' }]),
      checkBot(queryEfimbot, 'efimbot').catch(() => [{ name: 'efimbot_db', status: 'error' as const, detail: 'DB connection failed' }]),
      checkSaxoToken().catch(() => ({ name: 'saxo_token', status: 'error' as const, detail: 'Check failed' })),
    ]);

    const components: HealthComponent[] = [
      ...goldbotComponents,
      saxoToken,
      ...petyabotComponents,
      ...vasjabotComponents,
      ...efimbotComponents,
    ];

    return NextResponse.json({ components });
  } catch (e) {
    return NextResponse.json({ error: (e as Error).message }, { status: 500 });
  }
}
