import { Pool } from 'pg';

function poolFor(name: string) {
  const connectionString = process.env[name + '_DATABASE_URL'];
  if (!connectionString) throw new Error('Missing database URL for ' + name);
  return new Pool({ connectionString, max: 5, idleTimeoutMillis: 30000, connectionTimeoutMillis: 5000 });
}

export const goldbotPool = poolFor('GOLDBOT');
export const petyabotPool = poolFor('PETYABOT');
export const vasjabotPool = poolFor('VASJABOT');
export const efimbotPool = poolFor('EFIMBOT');
export const dashboardPool = poolFor('DASHBOARD');

export async function queryGoldbot(text: string, params?: unknown[]) {
  const client = await goldbotPool.connect();
  try {
    return await client.query(text, params);
  } finally {
    client.release();
  }
}

export async function queryPetyabot(text: string, params?: unknown[]) {
  const client = await petyabotPool.connect();
  try {
    return await client.query(text, params);
  } finally {
    client.release();
  }
}

export async function queryVasjabot(text: string, params?: unknown[]) {
  const client = await vasjabotPool.connect();
  try {
    await client.query("SET search_path TO vasja, public");
    return await client.query(text, params);
  } finally {
    client.release();
  }
}

export async function queryDashboard(text: string, params?: unknown[]) {
  const client = await dashboardPool.connect();
  try {
    return await client.query(text, params);
  } finally {
    client.release();
  }
}
export async function queryEfimbot(text: string, params?: unknown[]) {
  const client = await efimbotPool.connect();
  try {
    await client.query("SET search_path TO efim, public");
    return await client.query(text, params);
  } finally {
    client.release();
  }
}
