## Architecture

A short tour of how `yfinance-go` is wired internally. For end-user docs see [api.md](api.md).

- [Package layout](#package-layout)
- [Request lifecycle](#request-lifecycle)
- [Yahoo session handshake](#yahoo-session-handshake)
- [Concurrency model](#concurrency-model)
- [Streaming output](#streaming-output)
- [Testing strategy](#testing-strategy)

---

## Package layout

```
yfinance-go/
├── finance.go                # main entrypoint
├── command/
│   ├── root.go               # cobra root command + global flags
│   └── download.go           # `finance download` subcommand
└── internal/
    ├── yahoo/
    │   ├── client.go         # HTTP client, cookie+crumb session
    │   ├── chart.go          # interval validation + URL builder
    │   └── bars.go           # response types + Flatten() (pure)
    └── output/
        └── ndjson.go         # mutex-guarded streaming encoder
```

The split between `chart.go` (pure URL building, no I/O) and `client.go` (network, statefully caches a crumb) is deliberate: `BuildChartURL`, `ValidateInterval`, and `ValidateRange` are tested in isolation without `httptest.Server`. Likewise `Flatten` lives in `bars.go` so response decoding stays pure.

---

## Request lifecycle

A single `finance download AAPL MSFT` invocation goes through:

```
cobra.Execute
  → command.runDownload
      ├─ open output (stdout or file)
      ├─ parseDates (YYYY-MM-DD → time.Time, default last 365d)
      ├─ ValidateInterval / ValidateRange
      └─ errgroup with worker cap
          per ticker:
            ├─ rate.Limiter.Wait
            ├─ yahoo.Client.Chart
            │    ├─ Crumb (lazy, cached)
            │    └─ GET /v8/finance/chart/{sym}?...&crumb=...
            ├─ yahoo.Flatten
            └─ output.NDJSON.Write
```

Errors at any step in a per-ticker branch are logged to stderr with the ticker prefix and joined via `errors.Join` — sibling goroutines keep running.

---

## Yahoo session handshake

Yahoo's `/v8/finance/chart` endpoint requires a `crumb` query parameter that's tied to session cookies. The `*yahoo.Client` handles this automatically:

```
first Chart() call:
  GET https://fc.yahoo.com                      → sets A1/A3 consent cookies in the jar
  GET https://query2.finance.yahoo.com/v1/test/getcrumb
                                                → body is the crumb string

subsequent Chart() calls:
  reuse cached crumb + cookie jar
```

The crumb is cached on the `*Client` under a mutex. The bootstrap and crumb URLs are configurable via `ClientOptions` so the test suite can stand up a fake Yahoo with `httptest.Server` and verify cookies, crumb caching, and error paths without touching the real API.

---

## Concurrency model

Per-ticker work runs under `errgroup.Group` with `SetLimit(workers)`:

```go
g, gctx := errgroup.WithContext(ctx)
g.SetLimit(workers)
for _, sym := range tickers {
    sym := sym
    g.Go(func() error {
        limiter.Wait(gctx)            // shared token bucket
        if err := fetchOne(...); err != nil {
            recordErr(sym, err)       // mutex-guarded append
        }
        return nil                    // never propagate — keep siblings alive
    })
}
g.Wait()
```

Two design choices worth flagging:

1. **Goroutines always return `nil`.** `errgroup` cancels the group's context as soon as any goroutine returns a non-nil error. We don't want one bad ticker to abort the run, so per-ticker errors are recorded out-of-band and the goroutine returns `nil`. The aggregated error is built from the recorded slice after `Wait`.
2. **Single shared `rate.Limiter`.** Yahoo throttles aggressively above ~10 rps; the limiter is keyed on the whole process, not per-worker. The default is 5 rps with a burst equal to the worker count, so a fresh run can saturate workers immediately and then settles into the steady-state rate.

---

## Streaming output

`internal/output.NDJSON` encodes each `TickerResult` to a buffer first, then writes the whole line under a mutex:

```go
var buf bytes.Buffer
json.NewEncoder(&buf).Encode(r)

n.mu.Lock()
defer n.mu.Unlock()
n.w.Write(buf.Bytes())
```

The buffer-then-single-Write pattern is what makes concurrent producers safe: even if two goroutines race, neither line will be interleaved mid-character. Output ordering is "first to finish" — preserving input order would require a reorder buffer that defeats streaming, so we trade order for latency.

Each `Bar` is fully populated before serialization (Yahoo's null-bar gaps are dropped in `Flatten`), so consumers never see partial objects.

---

## Testing strategy

| Layer | Approach |
| --- | --- |
| `bars.go` (`Flatten`) | Pure-function tests against fixture JSON. No network. |
| `chart.go` (validation, URL builder) | Table tests for intervals + range caps; URL parse-and-assert tests. |
| `client.go` | `httptest.Server` mimicking Yahoo's bootstrap, getcrumb, and chart endpoints. Asserts crumb caching, cookie propagation, and error mapping. |
| `output/ndjson.go` | Concurrent-write test (50 goroutines) that checks every output line decodes as valid JSON. |
| `command/download.go` | Injects a `chartFetcher` interface fake — exercises date parsing, multi-ticker fan-out, error tolerance, and the worker concurrency cap (asserts 2 ≤ max in-flight ≤ N). |

The whole suite runs in under 10 seconds with `go test ./...`. The slowest test is the worker-cap assertion, which uses a 20ms sleep inside the fake fetcher to force overlap.
