import urllib.request, json, time, sys
sys.stdout.reconfigure(encoding='utf-8')

BASE = "https://data-api.polymarket.com"
HEADERS = {"User-Agent": "market-activity/1.0", "Accept": "application/json"}

def fetch(url):
    req = urllib.request.Request(url, headers=HEADERS)
    with urllib.request.urlopen(req, timeout=30) as resp:
        return json.loads(resp.read().decode())

now = int(time.time())
day_ago = now - 86400
two_days_ago = now - 172800

traders = {f'Wallet {i}': wallet for i, wallet in enumerate(sys.argv[1:], 1)}
if not traders:
    raise SystemExit("Pass one or more public wallet addresses as arguments.")

for name, wallet in traders.items():
    try:
        url = f"{BASE}/trades?user={wallet}&limit=10000"
        trades = fetch(url)
        total = len(trades)
        
        last_24h = [t for t in trades if t.get('timestamp', 0) >= day_ago]
        last_48h = [t for t in trades if t.get('timestamp', 0) >= two_days_ago]
        
        vol_24h = sum(t['size'] * t['price'] for t in last_24h)
        vol_48h = sum(t['size'] * t['price'] for t in last_48h)
        
        if last_48h:
            sizes = [t['size'] * t['price'] for t in last_48h]
            avg_size = sum(sizes) / len(sizes)
            min_size = min(sizes)
            max_size = max(sizes)
        else:
            avg_size = min_size = max_size = 0
        
        markets_24h = set(t.get('title', '') for t in last_24h)
        markets_48h = set(t.get('title', '') for t in last_48h)

        serie_a = [t for t in last_48h if 'Serie' in t.get('title', '') or 'Serie' in t.get('icon', '')]
        ncaab = [t for t in last_48h if 'NCAA' in t.get('title', '') or 'March' in t.get('title', '')]
        
        print(f"\n{'='*55}")
        print(f"  {name}")
        print(f"{'='*55}")
        print(f"  Total trades fetched (API max): {total}")
        print(f"  Trades last 24h: {len(last_24h)}")
        print(f"  Trades last 48h: {len(last_48h)}")
        print(f"  Volume 24h: ${vol_24h:,.2f}")
        print(f"  Volume 48h: ${vol_48h:,.2f}")
        print(f"  Avg trade size: ${avg_size:,.2f}")
        print(f"  Min trade: ${min_size:,.2f}")
        print(f"  Max trade: ${max_size:,.2f}")
        print(f"  Unique markets 24h: {len(markets_24h)}")
        print(f"  Unique markets 48h: {len(markets_48h)}")
        print(f"  Est. trades/day: ~{len(last_24h)}")
        print(f"  Serie A trades (fees!): {len(serie_a)}")
        print(f"  NCAA trades (fees!): {len(ncaab)}")
        
        if trades:
            oldest = min(t['timestamp'] for t in trades)
            days_span = (now - oldest) / 86400
            print(f"  Data spans: {days_span:.1f} days")
            print(f"  Est. total trades/week: ~{int(total / days_span * 7)}")

    except Exception as e:
        print(f"{name}: ERROR - {e}")
    
    time.sleep(1)  # rate limit
