# Anchored VWAP trading bot for BingX

**Live trading warning.** Startup can change leverage and margin settings. The order manager can place and cancel real orders and close positions.

The strategy derives anchors from daily candles, tracks volume-weighted prices and evaluates signals on four-hour candles with an hourly RSI filter. The Go service also reconciles entry fees and realized results with the exchange. The separate [breakout module](breakout/) preserves a different strategy and its own configuration schema.

The source reads `DATABASE_URL`, `BINGX_API_KEY` and `BINGX_SECRET_KEY` from the environment. Strategy settings and exchange URLs follow the YAML schema in `internal/config`. Private settings, database contents, provisioning and diagnostic commands are excluded. The source was reviewed statically and has not been built or run for this release.
