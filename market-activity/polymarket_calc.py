import urllib.request
import json
import sys
sys.stdout.reconfigure(encoding='utf-8')

BASE = "https://data-api.polymarket.com"

def fetch(url):
    req = urllib.request.Request(url)
    with urllib.request.urlopen(req, timeout=15) as resp:
        return json.loads(resp.read().decode())


traders = {f'Wallet {i}': wallet for i, wallet in enumerate(sys.argv[1:], 1)}
if not traders:
    raise SystemExit("Pass one or more public wallet addresses as arguments.")

import time
now = int(time.time())
day_ago = now - 86400
two_days_ago = now - 172800

for name, wallet in traders.items():
    url = f"{BASE}/trades?user={wallet}&limit=10000"
    try:
        trades = fetch(url)
        total = len(trades)
        
        last_24h = [t for t in trades if t.get('timestamp', 0) >= day_ago]
        last_48h = [t for t in trades if t.get('timestamp', 0) >= two_days_ago]
        
        vol_24h = sum(t.get('size', 0) * t.get('price', 0) for t in last_24h)
        vol_48h = sum(t.get('size', 0) * t.get('price', 0) for t in last_48h)
        
        if last_48h:
            sizes = [t.get('size', 0) * t.get('price', 0) for t in last_48h]
            avg_size = sum(sizes) / len(sizes)
            min_size = min(sizes) if sizes else 0
            max_size = max(sizes) if sizes else 0
        else:
            avg_size = min_size = max_size = 0
        
        markets_48h = set(t.get('title', '') for t in last_48h)
        
        print(f"\n{'='*50}")
        print(f"  {name}")
        print(f"{'='*50}")
        print(f"  Total trades fetched: {total}")
        print(f"  Trades last 24h: {len(last_24h)}")
        print(f"  Trades last 48h: {len(last_48h)}")
        print(f"  Volume 24h: ${vol_24h:,.2f}")
        print(f"  Volume 48h: ${vol_48h:,.2f}")
        print(f"  Avg trade size: ${avg_size:,.2f}")
        print(f"  Min trade: ${min_size:,.2f}")
        print(f"  Max trade: ${max_size:,.2f}")
        print(f"  Unique markets (48h): {len(markets_48h)}")
        print(f"  Est. trades per day: {len(last_48h) // 2 if last_48h else 0}")
        
    except Exception as e:
        print(f"{name}: ERROR - {e}")
