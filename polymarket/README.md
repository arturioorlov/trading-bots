# Polymarket Bots

Historical Go source for market data, copy-trade simulation, position maintenance and a local dashboard. It includes CLOB order signing and submission, a circuit breaker, and a separate Chat Completions scorer that is available as a library component.

**Live order risk.** The order client can send real orders with your credentials. Review the code and use an isolated simulation database before supplying exchange credentials. The cleanup and price-updater commands update database rows.

The module and checksums record the original Go dependencies. The commands expect a PostgreSQL schema with the tables described by the SQL queries in `internal/db` and `cmd`. Supply the connection string through `POLY_DATABASE_DSN`. The dashboard listens on loopback and reads `POLY_DASHBOARD_USER` and `POLY_DASHBOARD_PASSWORD`.

The copy command loads an operator-supplied YAML file through its `-config` flag. Use `dry_run: true` and provide a synthetic initial simulation balance. The order library reads wallet and API material through `POLY_PRIVATE_KEY`, `POLY_API_KEY`, `POLY_API_SECRET`, `POLY_PASSPHRASE` and `POLY_FUNDER_ADDRESS`. Live signing also requires `POLY_EXCHANGE_ADDRESS`. The scorer reads `OPENAI_API_KEY` and optionally `AI_SCORER_MODEL`.

The cleaned snapshot was reviewed statically. Build and runtime behavior have not been verified.
