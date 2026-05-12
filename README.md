## yfinance-go

`yfinance-go` is a CLI for downloading financial market data from [Yahoo! Finance](https://finance.yahoo.com/). It emits one JSON object per ticker (NDJSON) on stdout so output streams cleanly into `jq`, files, or downstream pipelines.

## Install

```bash
go install github.com/bishop-bot/yfinance-go@latest
```

Or build from source:

```bash
git clone https://github.com/bishop-bot/yfinance-go.git
cd yfinance-go
go build -o yfinance .
```

## Quick start

Download one year of daily bars for a single ticker:

```bash
yfinance download AAPL
```

Multiple tickers, fetched concurrently:

```bash
yfinance download AAPL MSFT GOOG
```

Specify a window and include adjusted close + dividends/splits:

```bash
yfinance download AAPL \
  --start 2024-01-02 \
  --end 2024-12-31 \
  --auto-adjust \
  --actions
```

Intraday data (Yahoo caps fine-grained intervals — see [docs/api.md](docs/api.md#interval-limits)):

```bash
yfinance download SPY --interval 5m --start 2026-04-01 --end 2026-04-30
```

Pipe into `jq` for ad-hoc analysis:

```bash
yfinance download AAPL MSFT | jq '{symbol, last_close: .bars[-1].close}'
```

Write to a file instead of stdout:

```bash
yfinance download AAPL --output aapl.ndjson
```

## Output format

One JSON object per line, grouped by ticker:

```json
{"symbol":"AAPL","interval":"1d","start":"2024-01-02T14:30:00Z","end":"2024-12-31T21:00:00Z","bars":[{"time":"2024-01-02T14:30:00Z","open":187.15,"high":188.44,"low":183.89,"close":185.64,"adj_close":184.91,"volume":82488700}],"actions":{"dividends":[{"time":"2024-02-09T14:30:00Z","amount":0.24}],"splits":[]}}
```

See [docs/api.md](docs/api.md) for the full schema, supported intervals, and library usage.

## Documentation

- [API reference](docs/api.md) — command flags, output schema, and using the package as a library.
- [Architecture](docs/architecture.md) — package layout, concurrency model, and the Yahoo cookie/crumb handshake.
