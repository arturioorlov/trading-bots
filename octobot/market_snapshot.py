"""Search the symbol keys of a local market catalog."""

import argparse
import json
from pathlib import Path


def match_markets(markets, fragment):
    if not isinstance(markets, dict):
        raise ValueError("Use a JSON object keyed by market symbol.")
    if not fragment:
        raise ValueError("Provide a nonempty symbol fragment.")
    matches = [symbol for symbol in markets.keys() if fragment in symbol]
    return matches[:10]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("catalog", type=Path, help="Sanitized JSON catalog")
    parser.add_argument("fragment", help="Case-sensitive symbol fragment")
    args = parser.parse_args()
    try:
        markets = json.loads(args.catalog.read_text(encoding="utf-8-sig"))
        matches = match_markets(markets, args.fragment)
    except (OSError, UnicodeError, json.JSONDecodeError):
        parser.error("Could not read a UTF-8 JSON catalog.")
    except ValueError as error:
        parser.error(str(error))
    print(json.dumps(matches, ensure_ascii=True, indent=2))


if __name__ == "__main__":
    main()
