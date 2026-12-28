"""Inspect the structure and execution flags of a local OctoBot profile."""

import argparse
import json
from pathlib import Path


def section(parent, key):
    value = parent.get(key)
    if not isinstance(value, dict):
        raise ValueError(f"Expected an object for {key}.")
    return value


def enabled(value):
    flag = value.get("enabled")
    if type(flag) is not bool:
        raise ValueError("Expected a boolean enabled flag.")
    return flag


def summarize(profile):
    if not isinstance(profile, dict):
        raise ValueError("Expected a profile object.")
    config = section(profile, "config")
    section(profile, "profile")
    currencies = section(config, "crypto-currencies")
    exchanges = section(config, "exchanges")

    enabled_currency_pairs = 0
    for currency in currencies.values():
        if not isinstance(currency, dict):
            raise ValueError("Expected a currency object.")
        pairs = currency.get("pairs")
        if not isinstance(pairs, list) or not all(isinstance(pair, str) and pair for pair in pairs):
            raise ValueError("Expected a list of market symbols.")
        if enabled(currency):
            enabled_currency_pairs += len(pairs)

    for exchange in exchanges.values():
        if not isinstance(exchange, dict):
            raise ValueError("Expected an exchange object.")

    return {
        "enabled_exchange_count": sum(enabled(exchange) for exchange in exchanges.values()),
        "enabled_currency_pair_count": enabled_currency_pairs,
        "trader_enabled": enabled(section(config, "trader")),
        "simulator_enabled": enabled(section(config, "trader-simulator")),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("profile", type=Path, help="Sanitized JSON profile")
    args = parser.parse_args()
    try:
        profile = json.loads(args.profile.read_text(encoding="utf-8-sig"))
        summary = summarize(profile)
    except (OSError, UnicodeError, json.JSONDecodeError):
        parser.error("Could not read a UTF-8 JSON profile.")
    except ValueError as error:
        parser.error(str(error))
    print(json.dumps(summary, indent=2))


if __name__ == "__main__":
    main()
