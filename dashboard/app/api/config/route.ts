import { NextResponse } from 'next/server';
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';

export const dynamic = 'force-dynamic';

async function snapshot(file: string) {
  const base = process.env.DASHBOARD_SNAPSHOTS;
  if (!base) return { stdout: '' };
  const stdout = await readFile(join(base, file), 'utf8').catch(() => '');
  return { stdout };
}








export async function GET() {
  try {
    const [goldbotRes, petyabotRes, vasjabotRes, efimbotRes] = await Promise.all([
      snapshot('goldbot.yaml'),
      snapshot('petyabot.yaml'),
      snapshot('vasjabot.yaml'),
      snapshot('efimbot.yaml'),
    ]);

    function parseYaml(text: string) {
      const config: Record<string, Record<string, string | number | boolean>> = {};
      let currentSection = 'general';
      for (const line of text.split('\n')) {
        const trimmed = line.trimEnd();
        if (!trimmed || trimmed.startsWith('#')) continue;
        const indent = line.length - line.trimStart().length;
        if (indent === 0 && trimmed.endsWith(':')) {
          currentSection = trimmed.replace(':', '');
          if (!config[currentSection]) config[currentSection] = {};
        } else if (indent >= 2) {
          const match = trimmed.match(/^\s+(\w[\w_]*)\s*:\s*(.+?)$/);
          if (match) {
            if (!config[currentSection]) config[currentSection] = {};
            let val: string | number | boolean = match[2].replace(/^["']|["']$/g, '');
            if (val === 'true') val = true;
            else if (val === 'false') val = false;
            else if (/^-?\d+\.?\d*$/.test(val)) val = parseFloat(val);
            if (!/(key|password|token|secret|host|address|user|account|chat|webhook|url|email|dsn|proxy)/i.test(currentSection + ' ' + match[1])) config[currentSection][match[1]] = val;
          }
        }
      }
      return config;
    }

    const goldbot = parseYaml(goldbotRes.stdout);
    const petyabot = parseYaml(petyabotRes.stdout);
    const vasjabot = parseYaml(vasjabotRes.stdout);
    const efimbot = parseYaml(efimbotRes.stdout);

    return NextResponse.json({
      configs: {
        goldbot: { raw: goldbotRes.stdout, parsed: goldbot },
        petyabot: { raw: petyabotRes.stdout, parsed: petyabot },
        vasjabot: { raw: vasjabotRes.stdout, parsed: vasjabot },
        efimbot: { raw: efimbotRes.stdout, parsed: efimbot },
      }
    });
  } catch (e) {
    return NextResponse.json({ error: (e as Error).message }, { status: 500 });
  }
}
