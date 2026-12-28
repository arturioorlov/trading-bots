# Bollinger Band scalper for BingX

**Live trading warning.** On startup this bot can cancel all open orders for the configured symbol and change leverage and margin settings. It can submit real orders.

This Go strategy combines Bollinger Band width, RSI and session filters. Its indicator calculations, consecutive stop tracking and position manager are in `internal/strategy`. Exchange requests and order handling are in `internal/bingx`.

The service reads `DATABASE_URL`, `BINGX_API_KEY` and `BINGX_SECRET_KEY` from the environment. Strategy settings and exchange URLs follow the YAML schema in `internal/config`. Private configuration, database contents and provisioning are excluded. The source was reviewed statically and has not been built or run for this release.
