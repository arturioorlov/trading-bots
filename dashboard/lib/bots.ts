// Single source of truth for bot metadata.

export type BotId = 'goldbot' | 'petyabot' | 'vasjabot' | 'efimbot';
export type Currency = 'EUR' | 'USDT';
export type ExchangeName = 'Saxo' | 'BingX';

export interface BotMeta {
  id: BotId;
  displayName: string;
  fullName: string;
  shortLabel: string;
  exchange: ExchangeName;
  symbol: string;
  currency: Currency;
  leverage: number;
  virtualPortfolio: number | null;
  startBalance: number | null;
  egressIp: string;
  egressNote: string;
  database: 'primary' | 'secondary';
  schema: string;
  accentHex: string;
  accentTailwind: string;
}

export const BOTS: Record<BotId, BotMeta> = {
  goldbot: {
    id: 'goldbot',
    displayName: 'GoldBot',
    fullName: 'GoldBot — Saxo XAU/EUR (SIM)',
    shortLabel: 'GLD',
    exchange: 'Saxo',
    symbol: 'XAU/EUR',
    currency: 'EUR',
    leverage: 1,
    virtualPortfolio: null,
    startBalance: null,
    egressIp: '',
    egressNote: '',
    database: 'primary',
    schema: 'public',
    accentHex: '#f59e0b',
    accentTailwind: 'amber',
  },
  petyabot: {
    id: 'petyabot',
    displayName: 'PetyaBot',
    fullName: 'PetyaBot — BingX XAUT-USDT (VST, 20x)',
    shortLabel: 'PTY',
    exchange: 'BingX',
    symbol: 'XAUT-USDT',
    currency: 'USDT',
    leverage: 20,
    virtualPortfolio: null,
    startBalance: null,
    egressIp: '',
    egressNote: '',
    database: 'secondary',
    schema: 'public',
    accentHex: '#06b6d4',
    accentTailwind: 'cyan',
  },
  vasjabot: {
    id: 'vasjabot',
    displayName: 'VasjaBot',
    fullName: 'VasjaBot — BingX BTC-USDT (VST, 20x)',
    shortLabel: 'VSJ',
    exchange: 'BingX',
    symbol: 'BTC-USDT',
    currency: 'USDT',
    leverage: 20,
    virtualPortfolio: null,
    startBalance: null,
    egressIp: '',
    egressNote: '',
    database: 'secondary',
    schema: 'vasja',
    accentHex: '#a78bfa',
    accentTailwind: 'purple',
  },
  efimbot: {
    id: 'efimbot',
    displayName: 'EfimBot',
    fullName: "EfimBot — BingX SHARK Multi (VST, 20x)",
    shortLabel: 'EFM',
    exchange: 'BingX',
    symbol: "Multi (25 alts)",
    currency: 'USDT',
    leverage: 20,
    virtualPortfolio: null,
    startBalance: null,
    egressIp: '',
    egressNote: '',
    database: 'secondary',
    schema: 'efim',
    accentHex: '#f472b6',
    accentTailwind: 'pink',
  },
};

export const BOT_LIST: BotMeta[] = [
  BOTS.goldbot,
  BOTS.petyabot,
  BOTS.vasjabot,
  BOTS.efimbot,
];

export const BOT_IDS: BotId[] = ['goldbot', 'petyabot', 'vasjabot', 'efimbot'];


export function fmtMoney(value: number | null | undefined, currency: Currency): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—';
  if (currency === 'EUR') {
    return new Intl.NumberFormat('en-US', {
      style: 'currency',
      currency: 'EUR',
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
    }).format(value);
  }
  return (
    new Intl.NumberFormat('en-US', {
      minimumFractionDigits: 2,
      maximumFractionDigits: 2,
    }).format(value) + ' USDT'
  );
}


export function fmtPnl(value: number | null | undefined, currency: Currency): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—';
  const sign = value > 0 ? '+' : '';
  return sign + fmtMoney(value, currency);
}


export function botAccentColorClass(botId: BotId): string {
  const accent = BOTS[botId].accentTailwind;
  return `text-${accent}-400`;
}


export function fmtPct(value: number | null | undefined): string {
  if (value === null || value === undefined || Number.isNaN(value)) return '—';
  const sign = value > 0 ? '+' : '';
  return sign + value.toFixed(2) + '%';
}
export const EFIMBOT_WHITELIST: string[] = [
  "TAO-USDT", "HYPE-USDT", "DOGE-USDT", "INJ-USDT", "ENA-USDT",
  "WLD-USDT", "ONDO-USDT", "FARTCOIN-USDT", "SOL-USDT", "APT-USDT",
  "AVAX-USDT", "ADA-USDT", "ARB-USDT", "OP-USDT", "SUI-USDT",
  "SEI-USDT", "TIA-USDT", "NEAR-USDT", "AAVE-USDT",
  "WIF-USDT", "FET-USDT", "LINK-USDT",
];
