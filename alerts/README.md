# Trade alerts

This Node.js worker polls four bot databases, keeps a per-trade message map, draws price and P&L charts and can send open, close, partial exit, health and daily summaries to Telegram. It uses `pg` and `canvas`.

All connections are supplied by the operator. The variables are `GOLDBOT_DATABASE_URL`, `PETYABOT_DATABASE_URL`, `VASJABOT_DATABASE_URL`, `EFIMBOT_DATABASE_URL`, `TELEGRAM_BOT_TOKEN` and `TELEGRAM_CHAT_ID`. No datasets or destination are included. Configuring the process enables outbound messages. Use only isolated synthetic data and a private test destination. Review what each message contains before connecting any service.
