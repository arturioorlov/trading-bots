# One dashboard for four trading bots

This dashboard brought Gold, Petya, Vasja and Efim together. The home page polls bot state, open and closed trades, summary statistics, feed health and recent ticks. The trades page provides filters and a detail view. Analytics groups the results by period and includes a heatmap.

## Where to start reading

- [Bot registry](lib/bots.ts) holds display names, currencies, instruments and schema mapping. Network addresses are empty and starting balances are unset in this edition.
- [Bot summaries](app/api/bots/route.ts) and [trade history](app/api/trades/route.ts) turn rows from different databases into common records.
- [Statistics](app/api/stats/route.ts) aggregates outcomes and computes drawdown and hold times. [Analytics](components/AnalyticsPage.tsx) renders the results.
- [Health](app/api/health/route.ts) compares the last update with the current time. [Balance lookup](lib/botBalance.ts) uses the historical broker integrations.

## Source edition

The recovered files were separate development snapshots. The page entry points, navigation, project configuration and missing Efim pool wrapper were reconstructed to show how they fit together. The original hosting layer, user authentication, database contents and private operations are excluded. The code has not been validated as a deployable application.

The UI uses Next.js App Router, React, Recharts and Tailwind CSS. The handlers run on Node.js with PostgreSQL via `pg`. Supply your own compatible schemas and read-only data in an isolated environment. The database module expects `GOLDBOT_DATABASE_URL`, `PETYABOT_DATABASE_URL`, `VASJABOT_DATABASE_URL`, `EFIMBOT_DATABASE_URL` and `DASHBOARD_DATABASE_URL`. See [db.ts](lib/db.ts) for schema selection. The balance adapters expect account data in private tables and a separate `SAXO_ACCOUNT_KEY` for Saxo. Replace these adapters with fixtures before exploring the views offline.

Remote shell access was removed from the log and configuration views. They accept sanitized text snapshots from a local directory selected by `DASHBOARD_SNAPSHOTS`. Leave it unset for empty snapshots. Only use synthetic logs and configuration files. Never point it at live credentials or raw logs.

Keep the dashboard private and bound to loopback. The recovered handlers lack an authentication layer and can disclose any data you connect to them. Do not expose the application to the internet.
