# Range breakout and scalping for BingX

**Live trading warning.** This variant changes leverage and margin settings and can place or cancel real orders.

This independent Go module preserves the session range breakout and EMA, RSI and ATR scalping strategies. Each strategy produces its own signals. The position manager handles exits.

The module reads `DATABASE_URL`, `BINGX_API_KEY` and `BINGX_SECRET_KEY` from the environment. It requires its own strategy and exchange settings as defined in `internal/config`. Private configuration, database contents, provisioning and diagnostic commands are excluded. The source was reviewed statically and has not been built or run for this release.
