package command

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bishop-bot/yfinance-go/internal/yahoo"
)

type fakeFetcher struct {
	calls   []yahoo.ChartRequest
	respond func(yahoo.ChartRequest) (*yahoo.ChartResponse, error)
}

func (f *fakeFetcher) Chart(_ context.Context, req yahoo.ChartRequest) (*yahoo.ChartResponse, error) {
	f.calls = append(f.calls, req)
	return f.respond(req)
}

func okResponse(symbol string) *yahoo.ChartResponse {
	body := fmt.Sprintf(`{"chart":{"result":[{"meta":{"symbol":%q,"dataGranularity":"1d"},"timestamp":[1704207600,1704294000],"indicators":{"quote":[{"open":[1,2],"high":[1.5,2.5],"low":[0.5,1.5],"close":[1.2,2.2],"volume":[1000,2000]}],"adjclose":[{"adjclose":[1.1,2.1]}]}}],"error":null}}`, symbol)
	var r yahoo.ChartResponse
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		panic(err)
	}
	return &r
}

func TestParseDates_DefaultsLastYearToToday(t *testing.T) {
	now := time.Date(2026, 5, 9, 12, 0, 0, 0, time.UTC)
	start, end, err := parseDates("", "", now)
	if err != nil {
		t.Fatalf("parseDates: %v", err)
	}
	if !end.Equal(now) {
		t.Errorf("end = %s, want %s", end, now)
	}
	wantStart := now.AddDate(-1, 0, 0)
	if !start.Equal(wantStart) {
		t.Errorf("start = %s, want %s", start, wantStart)
	}
}

func TestParseDates_ExplicitDates(t *testing.T) {
	now := time.Date(2026, 5, 9, 0, 0, 0, 0, time.UTC)
	start, end, err := parseDates("2024-01-02", "2024-12-31", now)
	if err != nil {
		t.Fatalf("parseDates: %v", err)
	}
	wantStart := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	wantEnd := time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC)
	if !start.Equal(wantStart) {
		t.Errorf("start = %s, want %s", start, wantStart)
	}
	if !end.Equal(wantEnd) {
		t.Errorf("end = %s, want %s", end, wantEnd)
	}
}

func TestParseDates_OnlyStartGiven_DefaultsEndToNow(t *testing.T) {
	now := time.Date(2026, 5, 9, 12, 0, 0, 0, time.UTC)
	start, end, err := parseDates("2024-01-02", "", now)
	if err != nil {
		t.Fatalf("parseDates: %v", err)
	}
	if !end.Equal(now) {
		t.Errorf("end = %s, want %s", end, now)
	}
	if !start.Equal(time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("start = %s", start)
	}
}

func TestParseDates_OnlyEndGiven_DefaultsStartToYearBeforeEnd(t *testing.T) {
	now := time.Date(2026, 5, 9, 12, 0, 0, 0, time.UTC)
	start, end, err := parseDates("", "2024-12-31", now)
	if err != nil {
		t.Fatalf("parseDates: %v", err)
	}
	wantEnd := time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC)
	if !end.Equal(wantEnd) {
		t.Errorf("end = %s, want %s", end, wantEnd)
	}
	if !start.Equal(wantEnd.AddDate(-1, 0, 0)) {
		t.Errorf("start = %s, want one year before end", start)
	}
}

func TestParseDates_RejectsBadFormat(t *testing.T) {
	now := time.Now()
	if _, _, err := parseDates("01/02/2024", "", now); err == nil {
		t.Error("expected error for non-ISO date")
	}
}

func TestRunDownload_SingleTickerEmitsOneNDJSONLine(t *testing.T) {
	fetcher := &fakeFetcher{respond: func(req yahoo.ChartRequest) (*yahoo.ChartResponse, error) {
		return okResponse(req.Symbol), nil
	}}
	var out, errOut bytes.Buffer

	err := runDownload(context.Background(), fetcher, &out, &errOut, downloadParams{
		Tickers:    []string{"AAPL"},
		Start:      time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		End:        time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
		Interval:   "1d",
		AutoAdjust: true,
	})
	if err != nil {
		t.Fatalf("runDownload: %v", err)
	}

	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1; output:\n%s", len(lines), out.String())
	}

	var got yahoo.TickerResult
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Symbol != "AAPL" {
		t.Errorf("Symbol = %q, want AAPL", got.Symbol)
	}
	if len(got.Bars) != 2 {
		t.Errorf("len(Bars) = %d, want 2", len(got.Bars))
	}
	if got.Bars[0].AdjClose == nil {
		t.Error("AdjClose should be set when AutoAdjust=true")
	}
}

func TestRunDownload_PassesFlagsToChartRequest(t *testing.T) {
	fetcher := &fakeFetcher{respond: func(req yahoo.ChartRequest) (*yahoo.ChartResponse, error) {
		return okResponse(req.Symbol), nil
	}}
	var out, errOut bytes.Buffer

	if err := runDownload(context.Background(), fetcher, &out, &errOut, downloadParams{
		Tickers:    []string{"AAPL"},
		Start:      time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		End:        time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
		Interval:   "1d",
		AutoAdjust: true,
		Actions:    true,
	}); err != nil {
		t.Fatalf("runDownload: %v", err)
	}

	if len(fetcher.calls) != 1 {
		t.Fatalf("Chart calls = %d, want 1", len(fetcher.calls))
	}
	got := fetcher.calls[0]
	if !got.IncludeAdjClose {
		t.Error("ChartRequest.IncludeAdjClose = false, want true")
	}
	if !got.IncludeActions {
		t.Error("ChartRequest.IncludeActions = false, want true")
	}
	if got.Interval != "1d" {
		t.Errorf("Interval = %q, want 1d", got.Interval)
	}
}

func TestRunDownload_MultipleTickersEachGetALine(t *testing.T) {
	fetcher := &fakeFetcher{respond: func(req yahoo.ChartRequest) (*yahoo.ChartResponse, error) {
		return okResponse(req.Symbol), nil
	}}
	var out, errOut bytes.Buffer

	if err := runDownload(context.Background(), fetcher, &out, &errOut, downloadParams{
		Tickers:  []string{"AAPL", "MSFT", "GOOG"},
		Start:    time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		End:      time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
		Interval: "1d",
	}); err != nil {
		t.Fatalf("runDownload: %v", err)
	}

	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want 3", len(lines))
	}

	seen := map[string]bool{}
	for _, l := range lines {
		var r yahoo.TickerResult
		if err := json.Unmarshal([]byte(l), &r); err != nil {
			t.Fatalf("decode: %v", err)
		}
		seen[r.Symbol] = true
	}
	for _, s := range []string{"AAPL", "MSFT", "GOOG"} {
		if !seen[s] {
			t.Errorf("missing ticker %s in output", s)
		}
	}
}

func TestRunDownload_PerTickerErrorDoesNotAbortRun(t *testing.T) {
	fetcher := &fakeFetcher{respond: func(req yahoo.ChartRequest) (*yahoo.ChartResponse, error) {
		if req.Symbol == "BAD" {
			return nil, errors.New("simulated network error")
		}
		return okResponse(req.Symbol), nil
	}}
	var out, errOut bytes.Buffer

	err := runDownload(context.Background(), fetcher, &out, &errOut, downloadParams{
		Tickers:  []string{"AAPL", "BAD", "MSFT"},
		Start:    time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		End:      time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
		Interval: "1d",
	})
	if err == nil {
		t.Fatal("runDownload returned nil error, want aggregated error including BAD")
	}
	if !strings.Contains(err.Error(), "BAD") {
		t.Errorf("error missing BAD ticker: %v", err)
	}
	if !strings.Contains(errOut.String(), "BAD") {
		t.Errorf("errOut missing BAD ticker: %s", errOut.String())
	}

	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d output lines, want 2 (AAPL and MSFT only)", len(lines))
	}
}

func TestRunDownload_RespectsWorkerConcurrencyLimit(t *testing.T) {
	var inFlight int32
	var maxInFlight int32

	fetcher := &fakeFetcher{respond: func(req yahoo.ChartRequest) (*yahoo.ChartResponse, error) {
		n := atomic.AddInt32(&inFlight, 1)
		defer atomic.AddInt32(&inFlight, -1)
		for {
			cur := atomic.LoadInt32(&maxInFlight)
			if n <= cur || atomic.CompareAndSwapInt32(&maxInFlight, cur, n) {
				break
			}
		}
		// Simulate latency so workers overlap.
		time.Sleep(20 * time.Millisecond)
		return okResponse(req.Symbol), nil
	}}

	var out, errOut bytes.Buffer
	tickers := []string{"A", "B", "C", "D", "E", "F", "G", "H"}
	err := runDownload(context.Background(), fetcher, &out, &errOut, downloadParams{
		Tickers:  tickers,
		Workers:  3,
		Start:    time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		End:      time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
		Interval: "1d",
	})
	if err != nil {
		t.Fatalf("runDownload: %v", err)
	}

	got := atomic.LoadInt32(&maxInFlight)
	if got > 3 {
		t.Errorf("max concurrent fetches = %d, want <= 3 (worker cap)", got)
	}
	if got < 2 {
		t.Errorf("max concurrent fetches = %d, want >= 2 (concurrency inactive)", got)
	}

	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != len(tickers) {
		t.Errorf("got %d lines, want %d", len(lines), len(tickers))
	}
}

func TestRunDownload_OutputLinesRemainWellFormedUnderConcurrency(t *testing.T) {
	fetcher := &fakeFetcher{respond: func(req yahoo.ChartRequest) (*yahoo.ChartResponse, error) {
		return okResponse(req.Symbol), nil
	}}
	var out, errOut bytes.Buffer

	tickers := make([]string, 30)
	for i := range tickers {
		tickers[i] = fmt.Sprintf("T%02d", i)
	}

	if err := runDownload(context.Background(), fetcher, &out, &errOut, downloadParams{
		Tickers:  tickers,
		Workers:  10,
		Start:    time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		End:      time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
		Interval: "1d",
	}); err != nil {
		t.Fatalf("runDownload: %v", err)
	}

	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if len(lines) != len(tickers) {
		t.Fatalf("got %d lines, want %d", len(lines), len(tickers))
	}
	for i, line := range lines {
		var r yahoo.TickerResult
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Errorf("line %d not valid JSON: %v\n%s", i, err, line)
		}
	}
}

func TestRunDownload_ChartErrorBodyTreatedAsTickerFailure(t *testing.T) {
	// When Yahoo returns 200 OK with chart.error populated, the Flatten step
	// must surface it as a per-ticker failure rather than crashing the run.
	fetcher := &fakeFetcher{respond: func(req yahoo.ChartRequest) (*yahoo.ChartResponse, error) {
		body := []byte(`{"chart":{"result":null,"error":{"code":"Not Found","description":"delisted"}}}`)
		var r yahoo.ChartResponse
		_ = json.Unmarshal(body, &r)
		return &r, nil
	}}
	var out, errOut bytes.Buffer

	err := runDownload(context.Background(), fetcher, &out, &errOut, downloadParams{
		Tickers:  []string{"DEAD"},
		Start:    time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		End:      time.Date(2024, 1, 5, 0, 0, 0, 0, time.UTC),
		Interval: "1d",
	})
	if err == nil {
		t.Fatal("expected error for delisted ticker")
	}
	if out.Len() != 0 {
		t.Errorf("out should be empty, got: %s", out.String())
	}
}
