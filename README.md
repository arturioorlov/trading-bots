# Trading bots and shared dashboard

A collection of retired trading projects in Go, TypeScript, JavaScript and Python. The [shared dashboard](dashboard/) combines four bots in one view. The Polymarket project has its own dashboard.

**Read before connecting any services.** Several programs can place real orders, cancel protective stops or change leverage on startup. No credentials, account records, wallet lists or live datasets are supplied. Read the individual project notes first. Keep experiments isolated from real accounts. This historical source collection has not been run as a single system and makes no claims about returns.

## Bots

| Source | Market and integration | What the code implements |
| --- | --- | --- |
| [Gold](gold/) | Gold via Saxo | Session breakout, EMA and RSI scalping, staged exits and reconciliation of protective orders |
| [Petya](petya/) | BingX | Anchored VWAP, multiple timeframes, RSI filtering and fee reconciliation. The earlier [breakout version](petya/breakout/) uses a different strategy |
| [Vasja](vasja/) | BingX | Bollinger Band width, RSI, session filters and limits on consecutive stops |
| [Efim](efim/) | BingX and Coinalyze | Open interest, volume, trend and spread filters, trailing exits and portfolio risk limits. The [earlier library](efim-legacy/) preserves breakout and scalping components |
| [Polymarket](polymarket/) | Prediction markets | Public market data, copy-trading simulation, order handling, price updates, a circuit breaker and a separate dashboard |

## Reading the system

The [dashboard registry](dashboard/lib/bots.ts) maps the four bots to their instruments and display currencies. The [trade history handler](dashboard/app/api/trades/route.ts) reads from the different database schemas and presents a common list. The [stats handler](dashboard/app/api/stats/route.ts) computes the aggregates used in the [analytics view](dashboard/components/AnalyticsPage.tsx). [Alerts](alerts/) polls for events separately and can send charts and summaries to a Telegram destination you configure.

The [Polymarket scorer](polymarket/internal/polymarket/scorer.go) uses a language model to assess markets. It is a library component. The [Saxo tools](saxo-tools/) include an optional text embedding step for knowledge retrieval. The other strategies above use explicit trading rules. The presence of these integrations does not establish which trades used AI.

## Supporting tools

- [Saxo tools](saxo-tools/) include quote streaming, candle aggregation, context gathering, calculations and a simulation-only position manager.
- [Backtests](backtests/) preserve three historical simulation experiments.
- [Market activity](market-activity/) contains two Python summaries that accept public wallet addresses as input.
- [OctoBot utilities](octobot/) filter a market list and inspect an offline profile snapshot.
- [Stream components](stream-components/) are standalone adaptations of retry queues, message parsing, rate limiting and logging.

Each folder documents its scope. The dashboard was assembled from recovered source snapshots with new page entry points. Some components need compatible database schemas, adapters or configuration. Deployment scripts, credential stores, live logs, private snapshots and one-off account maintenance commands are excluded.

