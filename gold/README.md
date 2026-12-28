# Gold trading bot for Saxo

**Live trading warning.** This code can place orders, close positions and cancel protective stops. Review the execution paths before supplying credentials.

The Go service combines a session breakout strategy with an EMA and RSI scalper. The position manager tracks staged exits, while separate reconciliation and cleanup routines compare recorded positions and stop orders with the broker.

This source snapshot keeps the broker client and PostgreSQL access layer. It reads `DATABASE_URL`, `SAXO_CLIENT_ID`, `SAXO_CLIENT_SECRET` and `SAXO_ACCOUNT_KEY` from the environment. The original OAuth flow expects a private token store in PostgreSQL and an external refresh process.

Strategy settings and broker URLs follow the YAML schema in `internal/config`. Private configuration, database contents, provisioning and operational scripts are excluded. The source was reviewed statically and has not been built or run for this release.
