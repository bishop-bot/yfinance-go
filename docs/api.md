## API reference

This document covers the `yfinance` CLI surface and the public Go packages it's built on.

- [CLI commands](#cli-commands)
- [Output schema](#output-schema)
- [Interval limits](#interval-limits)
- [Library usage](#library-usage)
- [Error handling](#error-handling)

---

## CLI commands

### `yfinance`

Root command. Persistent flags apply to every subcommand.

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--timeout` | duration | `30s` | Per-request HTTP timeout. |
| `--user-agent` | string | `yfinance-go/0.1` | `User-Agent` header sent to Yahoo. |
| `-v, --verbose` | bool | `false` | Verbose logging to stderr. |

### `yfinance download TICKER [TICKER...]`

Fetches historical OHLCV bars for one or more tickers and emits NDJSON.

| Flag | Type | Default | Description |
| --- | --- | --- | --- |
| `--start` | string (`YYYY-MM-DD`) | `--end` minus 1 year | Start of the window, inclusive. |
| `--end` | string (`YYYY-MM-DD`) | today (UTC) | End of the window, inclusive. |
| `--interval` | string | `1d` | Bar size. See [Interval limits](#interval-limits). |
| `--workers` | int | `5` | Concurrent fetchers. Each ticker is fetched in its own goroutine, capped by this value. |
| `--auto-adjust` | bool | `false` | Include split/dividend-adjusted close (`adj_close`). |
| `--actions` | bool | `false` | Include dividend and split events under `actions`. |
| `-o, --output` | string | `-` | Output file path; `-` writes to stdout. |

**Exit codes**

| Code | Meaning |
| --- | --- |
| `0` | All tickers succeeded. |
| `1` | At least one ticker failed. Per-ticker error lines are written to stderr; successful tickers are still emitted to stdout. |

**Examples**

```bash
yfinance download AAPL
yfinance download AAPL MSFT GOOG --workers 10
yfinance download SPY --interval 1h --start 2026-04-01 --end 2026-05-01
yfinance download AAPL --auto-adjust --actions --output aapl.ndjson
```

---

## Output schema

Each line of stdout is one JSON object representing a single ticker.

```json
{
  "symbol": "AAPL",
  "interval": "1d",
  "start": "2024-01-02T14:30:00Z",
  "end":   "2024-12-31T21:00:00Z",
  "bars": [
    {
      "time":      "2024-01-02T14:30:00Z",
      "open":      187.15,
      "high":      188.44,
      "low":       183.89,
      "close":     185.64,
      "adj_close": 184.91,
      "volume":    82488700
    }
  ],
  "actions": {
    "dividends": [
      { "time": "2024-02-09T14:30:00Z", "amount": 0.24 }
    ],
    "splits": [
      { "time": "2020-08-31T13:30:00Z", "numerator": 4, "denominator": 1 }
    ]
  }
}
```

**Field reference**

| Field | Type | Notes |
| --- | --- | --- |
| `symbol` | string | The ticker as Yahoo resolved it (may be canonicalized). |
| `interval` | string | Echoed from `--interval`. |
| `start`, `end` | RFC3339 timestamp | First and last bar in the response, in UTC. |
| `bars[].time` | RFC3339 timestamp | UTC timestamp at the start of the bar. |
| `bars[].open/high/low/close` | float64 | OHLC prices in the instrument's quote currency. |
| `bars[].adj_close` | float64 \| omitted | Present only when `--auto-adjust` is set. |
| `bars[].volume` | int64 | Share volume for the bar. |
| `actions` | object \| omitted | Present only when `--actions` is set. |
| `actions.dividends[].amount` | float64 | Per-share dividend amount. |
| `actions.splits[].numerator` / `.denominator` | float64 | Split ratio (e.g. 4:1 → numerator=4, denominator=1). |

**Notes on null bars.** Yahoo emits `null` for OHLCV components on non-trading minutes inside an intraday window. These are dropped before serialization, so every emitted bar has a complete set of values.

---

## Interval limits

Yahoo enforces per-request range caps on fine-grained intervals. The CLI validates these client-side and returns an error before any network call:

| Interval | Max range per request |
| --- | --- |
| `1m` | 7 days |
| `2m`, `5m`, `15m`, `30m`, `90m` | 60 days |
| `60m`, `1h` | 730 days |
| `1d`, `5d`, `1wk`, `1mo`, `3mo` | unlimited |

If your `[start, end]` window exceeds the cap for the chosen interval, narrow the window or split the request — the CLI does not auto-chunk in v1.

---

## Library usage

The package is importable. Two layers are exported: a `*yahoo.Client` for HTTP fetching and pure helpers for parsing.

```go
import (
    "context"
    "encoding/json"
    "os"
    "time"

    "github.com/bishop-bot/yfinance-go/internal/yahoo"
)

func main() {
    client := yahoo.NewClient(yahoo.ClientOptions{
        UserAgent: "my-app/1.0",
    })

    resp, err := client.Chart(context.Background(), yahoo.ChartRequest{
        Symbol:          "AAPL",
        Start:           time.Now().AddDate(-1, 0, 0),
        End:             time.Now(),
        Interval:        "1d",
        IncludeAdjClose: true,
        IncludeActions:  true,
    })
    if err != nil { panic(err) }

    result, err := yahoo.Flatten(resp, yahoo.FlattenOptions{
        IncludeAdjClose: true,
        IncludeActions:  true,
    })
    if err != nil { panic(err) }

    json.NewEncoder(os.Stdout).Encode(result)
}
```

> The `internal/` prefix means the import path is restricted to this module. If you need it as a public dependency, open an issue and we'll promote `yahoo` out of `internal/`.

### Key types

| Type | Purpose |
| --- | --- |
| `yahoo.ClientOptions` | Configures the HTTP client, User-Agent, and bootstrap/crumb URLs (test injection point). |
| `yahoo.Client` | HTTP client. Lazily fetches and caches Yahoo's session crumb on first `Chart` call. |
| `yahoo.ChartRequest` | Parameters for a single chart fetch. Validated by `BuildChartURL` and `Client.Chart`. |
| `yahoo.ChartResponse` | Raw decoded body from Yahoo's `/v8/finance/chart` endpoint. |
| `yahoo.Flatten` | Pure function turning a `ChartResponse` into a `TickerResult`. Skips null bars. |
| `yahoo.TickerResult` | Final per-ticker shape — what NDJSON serializes. |
| `yahoo.ValidateInterval`, `yahoo.ValidateRange` | Standalone validators if you build `ChartRequest`s yourself. |

---

## Error handling

The CLI distinguishes three failure modes:

1. **Validation errors** (bad `--interval`, malformed dates, out-of-range window): surfaced before any HTTP call. The process exits non-zero and no output is written.
2. **Per-ticker errors** (network failure, delisted symbol, Yahoo `chart.error` payload): logged to stderr with the ticker prefix; the run continues with remaining tickers.
3. **Bootstrap errors** (cookie or crumb fetch failed): surfaced once on the first `Chart` call. Subsequent calls in the same process will retry.

Per-ticker errors are joined via `errors.Join` and returned from `runDownload`, which causes the CLI to exit `1` after printing all successful tickers.
