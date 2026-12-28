# Momentum Scanner

Historical Go source for a long-only momentum scanner using open interest, volume, trend and spread filters. It includes position exits, trailing and break-even logic, portfolio risk, BingX and Coinalyze adapters, PostgreSQL storage, and optional Telegram notifications.

**Live order risk.** This code can send real orders with your own exchange keys. Dry-run mode is the default when the setting is absent. Review the configuration and keep `dry_run: true` while inspecting the code in an isolated environment.

The `cmd/momentum` command accepts `-config` for an operator-supplied YAML file. The field names are defined in `internal/config/config.go`. Supply `EFIM_DATABASE_DSN`, `BINGX_API_KEY`, `BINGX_SECRET_KEY` and `COINALYZE_API_KEY` as environment variables. Notifications also use `TELEGRAM_BOT_TOKEN` and `TELEGRAM_CHAT_ID` when enabled. The command expects a compatible PostgreSQL database. The included DDL extends the existing momentum schema. Set the connection search path to that schema if the tables are outside the default search path.

This is the assembled momentum version, using the cohesive source snapshot to supply dependencies absent from the loose scanner files. Retained strategies and execution paths were reviewed statically. Build and runtime behavior have not been verified.

