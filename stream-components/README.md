# Bot integration components

A set of small components extracted and adapted from private automation projects. The code here handles unreliable inputs, delayed delivery and diagnostics. All tests use synthetic data. The packages make no network requests and need no accounts or third-party packages.

## Run locally

Use Go 1.22 or newer and Node.js 20 or newer. Run these commands from the project root.

```sh
go test -count=1 -cover ./...
go vet ./...
node --test frames/parse.test.mjs
```

## Code review tour

| Component | Failure case to look for | Test |
| --- | --- | --- |
| [Go · wire](wire/numbers.go) | An API changes a JSON number into a string. A long ID loses precision if converted to a float. | [Field types and limits](wire/numbers_test.go) |
| [Go · retryq](retryq/buffer.go) | The receiving channel fills halfway through a batch. The unsent suffix stays in order. | [Partial flush](retryq/buffer_test.go) |
| [Go · apiguard](apiguard/limit.go) | Requests run out of tokens or get throttled. A caller can cancel while waiting. | [Burst, cancellation and recovery](apiguard/guard_test.go) |
| [Go · eventlog](eventlog/log.go) | Multiple goroutines write quoted or multiline text to the same log. | [JSON output and write errors](eventlog/log_test.go) |
| [Node.js · frames](frames/parse.mjs) | A binary buffer contains multiple messages, truncated data or a 64-bit ID. | [Synthetic frames](frames/parse.test.mjs) |

## What changed during extraction

- **Wire format.** The original adapters accept quoted and unquoted numbers. This version rejects non-finite float values and refuses to truncate a fraction or overflow an integer. An empty string or JSON null still maps to zero. Use an optional field when missing values must remain distinguishable. External IDs preserve quoted leading zeros and decode escaped characters.
- **Delivery.** The buffer keeps the original nonblocking flush behavior. It has no transport or background sender. The caller drains the ready channel and retries the flush. The oldest pending message is dropped when the bounded backlog fills. There is no durability guarantee.
- **Client health.** The [health counter](apiguard/health.go) accepts a failure limit and stores no error text. A success clears the current streak. The lifetime error rate stays cumulative. The limiter caps its backoff counter before shifting. A success resets the next delay without cancelling an existing pause.
- **Logging.** The logger writes to an injected sink, propagates write failures and never exits the process. Level parsing keeps the original case-sensitive behavior, with info as the fallback. The caller is responsible for keeping private fields out of log messages.
- **Parsing.** The decoder expects complete frame buffers. It checks declared lengths and rejects truncation. Malformed JSON is returned as untrusted text. Opaque payloads expose only their length.

The original applications, decision logic, provider clients and operational data are excluded. The test suite was written for this standalone extraction.
