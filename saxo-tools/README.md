# Saxo simulation and market data tools

These CommonJS scripts are a source selection from a foreign exchange workflow. Broker requests use Saxo simulation endpoints. **The position manager submits market orders and cancels and replaces protective orders in simulation. Keep it isolated from live accounts.** Scripts that use PostgreSQL can change records.

## What the scripts do

- `saxo-ws-bridge.js` subscribes to quotes, positions and orders, records ticks and detects interruptions. `parse-message.js` decodes multiple frames from a buffer and stops at a truncated frame.
- `candle-builder.js` aggregates bid prices into candles from one minute through one week. `load-history.js` and `gap-filler.js` request historical candles from a separate feed.
- `get-quotes.js` retrieves bid and ask prices. `get-market-context.js` queries Yahoo Finance and applies fixed market heuristics.
- `calc-pnl.js` estimates pip changes, target progress and euro values. Its conversion shortcut assumes USD or JPY quote currencies.
- `manage-positions.js` handles staged exits. A rejected replacement can leave an order missing, and local records can diverge from broker state. This script requires `ALLOW_SIM_ORDERS=yes`.
- `embed-knowledge.js` sends titles and text excerpts to OpenAI in batches and stores the returned vectors. This can incur charges. It requires `OPENAI_API_KEY` and `ALLOW_EMBEDDING_UPLOAD=yes`. Use only material cleared for external processing.

## Scope and configuration

The scripts read settings from the environment. Each tool only needs its relevant settings. Broker access uses `SAXO_ACCESS_TOKEN`, `SAXO_CLIENT_KEY` and `SAXO_ACCOUNT_KEY`. Database access uses `DATABASE_URL`. The historical feed uses `CANDLE_FEED_URL` and accepts an instrument code, horizon and count.

Private configuration, database schemas and records, knowledge content, credential provisioning, automatic token refresh and deployment scripts are excluded. The SQL expects existing tables. Embedding storage requires a vector column. This selection uses generic table and order prefixes, omits local file logging and scheduled cleanup, and adds frame bounds checks and explicit opt-ins. It has received static review only.
