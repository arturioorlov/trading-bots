import { NextRequest, NextResponse } from 'next/server';
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';

export const dynamic = 'force-dynamic';

async function snapshot(file: string) {
  const base = process.env.DASHBOARD_SNAPSHOTS;
  if (!base) return { stdout: '' };
  const stdout = await readFile(join(base, file), 'utf8').catch(() => '');
  return { stdout };
}








interface LogEntry {
  ts: string;
  bot: string;
  source: string;
  level: string;
  msg: string;
  output?: string;
  exit?: number;
}

async function getGoldbotErrors(limit: number, level: string): Promise<LogEntry[]> {
  try {
    const result = await snapshot('goldbot-errors.log');
    const stdout = result.stdout.trim().split('\n').slice(-Math.max(1, Math.min(limit, 500))).join('\n');
    const lines = stdout.trim().split('\n').filter(Boolean);
    return lines.map(line => {
      try {
        const j = JSON.parse(line);
        return {
          ts: j.ts || j.time || '',
          bot: 'goldbot',
          source: j.source || 'xauusd-bot',
          level: j.level || (j.error ? 'ERROR' : 'WARN'),
          msg: j.msg || j.message || j.output?.substring(0, 200) || '',
          output: j.output,
          exit: j.exit,
        };
      } catch(e) { return null; }
    }).filter(Boolean) as LogEntry[];
  } catch(e) { return []; }
}

async function getGoldbotJournal(limit: number): Promise<LogEntry[]> {
  try {
    const result = await snapshot('goldbot.log');
    const stdout = result.stdout.trim().split('\n').slice(-Math.max(1, Math.min(limit, 500))).join('\n');
    const lines = stdout.trim().split('\n').filter(Boolean);
    return lines.map(line => {
      try {
        const j = JSON.parse(line);
        if (j.level !== 'ERROR' && j.level !== 'WARN') return null;
        return {
          ts: j.time || '',
          bot: 'goldbot',
          source: j.bot || 'xauusd-bot',
          level: j.level,
          msg: j.msg || '',
        };
      } catch(e) { return null; }
    }).filter(Boolean) as LogEntry[];
  } catch(e) { return []; }
}

async function getVasjabotJournal(limit: number): Promise<LogEntry[]> {
  try {
    const result = await snapshot('vasjabot.log');
    const stdout = result.stdout.trim().split('\n').slice(-Math.max(1, Math.min(limit, 500))).join('\n');
    const lines = stdout.trim().split('\n').filter(Boolean);
    return lines.map(line => {
      try {
        const j = JSON.parse(line);
        if (j.level !== 'ERROR' && j.level !== 'WARN') return null;
        return {
          ts: j.time || j.ts || '',
          bot: 'vasjabot',
          source: 'vasja-xau',
          level: j.level,
          msg: j.msg || j.message || '',
          output: j.data ? JSON.stringify(j.data) : undefined,
        };
      } catch(e) { return null; }
    }).filter(Boolean) as LogEntry[];
  } catch(e) { return []; }
}

async function getEfimbotJournal(limit: number): Promise<LogEntry[]> {
  try {
    const result = await snapshot('efimbot.log');
    const stdout = result.stdout.trim().split('\n').slice(-Math.max(1, Math.min(limit, 500))).join('\n');
    const lines = stdout.trim().split('\n').filter(Boolean);
    return lines.map(line => {
      try {
        const j = JSON.parse(line);
        if (j.level !== 'ERROR' && j.level !== 'WARN') return null;
        return {
          ts: j.time || j.ts || '',
          bot: 'efimbot',
          source: 'efim-xau',
          level: j.level,
          msg: j.msg || j.message || '',
          output: j.data ? JSON.stringify(j.data) : undefined,
        };
      } catch(e) { return null; }
    }).filter(Boolean) as LogEntry[];
  } catch(e) { return []; }
}

async function getPetyabotJournal(limit: number): Promise<LogEntry[]> {
  try {
    const result = await snapshot('petyabot.log');
    const stdout = result.stdout.trim().split('\n').slice(-Math.max(1, Math.min(limit, 500))).join('\n');
    const lines = stdout.trim().split('\n').filter(Boolean);
    return lines.map(line => {
      try {
        const j = JSON.parse(line);
        if (j.level !== 'ERROR' && j.level !== 'WARN') return null;
        return {
          ts: j.time || j.ts || '',
          bot: 'petyabot',
          source: 'petya-xau',
          level: j.level,
          msg: j.msg || j.message || '',
          output: j.data ? JSON.stringify(j.data) : undefined,
        };
      } catch(e) { return null; }
    }).filter(Boolean) as LogEntry[];
  } catch(e) { return []; }
}

export async function GET(request: NextRequest) {
  const { searchParams } = new URL(request.url);
  const bot = searchParams.get('bot') || 'all';
  const limit = Math.min(parseInt(searchParams.get('limit') || '100'), 500);
  const source = searchParams.get('source') || 'all';

  try {
    let logs: LogEntry[] = [];

    if (bot === 'all' || bot === 'goldbot') {
      const [fileErrors, journalErrors] = await Promise.all([
        getGoldbotErrors(limit, source),
        getGoldbotJournal(limit),
      ]);
      logs.push(...fileErrors, ...journalErrors);
    }

    if (bot === 'all' || bot === 'petyabot') {
      const petyaErrors = await getPetyabotJournal(limit);
      logs.push(...petyaErrors);
    }

    if (bot === 'all' || bot === 'vasjabot') {
      const vasjaErrors = await getVasjabotJournal(limit);
      logs.push(...vasjaErrors);
    }

    if (bot === 'all' || bot === 'efimbot') {
      const efimErrors = await getEfimbotJournal(limit);
      logs.push(...efimErrors);
    }

    const seen = new Set<string>();
    logs = logs.filter(l => {
      const key = `${l.ts}-${l.msg.substring(0, 50)}`;
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    });

    logs.sort((a, b) => new Date(b.ts).getTime() - new Date(a.ts).getTime());
    logs = logs.slice(0, limit);

    return NextResponse.json({ logs, total: logs.length });
  } catch (e) {
    return NextResponse.json({ error: (e as Error).message }, { status: 500 });
  }
}
