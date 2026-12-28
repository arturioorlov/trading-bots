# OctoBot snapshot utilities

These Python 3 scripts read explicit local JSON files and print results. They have no third-party dependencies, do not contact exchanges, and do not modify inputs.

- **market_snapshot.py** takes a catalog path and a case-sensitive fragment. Give it a JSON object keyed by market symbol. It preserves the original substring filter and returns the first ten matches in catalog order.
- **profile_summary.py** takes an OctoBot profile path. It inspects the config and profile sections found in the original work and reports enabled exchange and pair counts plus trader and simulator flags. The validator is a local adaptation of the original profile inspection workflow. It does not report account names, exchange names, symbols, or strategy parameters.

Supply synthetic or independently sanitized snapshots. These tools do not establish that a market is live, that a profile is compatible with every OctoBot version, or that it is safe to use for trading.
