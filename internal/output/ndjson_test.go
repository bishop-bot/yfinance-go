package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bishop-bot/yfinance-go/internal/yahoo"
)

func sampleResult(symbol string) *yahoo.TickerResult {
	return &yahoo.TickerResult{
		Symbol:   symbol,
		Interval: "1d",
		Start:    time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC),
		End:      time.Date(2024, 1, 3, 0, 0, 0, 0, time.UTC),
		Bars: []yahoo.Bar{
			{Time: time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC), Open: 1, High: 2, Low: 0.5, Close: 1.5, Volume: 1000},
		},
	}
}

func TestNDJSONWriter_WritesOneLinePerTicker(t *testing.T) {
	var buf bytes.Buffer
	w := NewNDJSON(&buf)

	if err := w.Write(sampleResult("AAPL")); err != nil {
		t.Fatalf("Write AAPL: %v", err)
	}
	if err := w.Write(sampleResult("MSFT")); err != nil {
		t.Fatalf("Write MSFT: %v", err)
	}

	out := buf.String()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2; output:\n%s", len(lines), out)
	}
	for i, line := range lines {
		var got map[string]any
		if err := json.Unmarshal([]byte(line), &got); err != nil {
			t.Errorf("line %d not valid JSON: %v\n%s", i, err, line)
		}
	}
}

func TestNDJSONWriter_PreservesTickerGrouping(t *testing.T) {
	var buf bytes.Buffer
	w := NewNDJSON(&buf)

	if err := w.Write(sampleResult("AAPL")); err != nil {
		t.Fatalf("Write: %v", err)
	}

	// Ensure each line is one ticker (symbol field present, bars array present
	// alongside it — i.e. NOT one-bar-per-line).
	var got struct {
		Symbol string      `json:"symbol"`
		Bars   []yahoo.Bar `json:"bars"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Symbol != "AAPL" {
		t.Errorf("Symbol = %q, want AAPL", got.Symbol)
	}
	if len(got.Bars) != 1 {
		t.Errorf("len(Bars) = %d, want 1", len(got.Bars))
	}
}

func TestNDJSONWriter_StreamsImmediately(t *testing.T) {
	// Each Write call must flush a complete line so downstream consumers see
	// results as they arrive, not at end-of-process.
	var buf bytes.Buffer
	w := NewNDJSON(&buf)

	if err := w.Write(sampleResult("AAPL")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if !strings.HasSuffix(buf.String(), "\n") {
		t.Errorf("expected trailing newline after first Write; got %q", buf.String())
	}
	beforeSecond := buf.Len()

	if err := w.Write(sampleResult("MSFT")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if buf.Len() <= beforeSecond {
		t.Error("second Write did not append to buffer")
	}
}

func TestNDJSONWriter_ConcurrentWritesAreLineSafe(t *testing.T) {
	var buf bytes.Buffer
	w := NewNDJSON(&buf)

	const n = 50
	done := make(chan struct{}, n)
	for i := 0; i < n; i++ {
		i := i
		go func() {
			defer func() { done <- struct{}{} }()
			sym := "T" + string(rune('A'+(i%26)))
			_ = w.Write(sampleResult(sym))
		}()
	}
	for i := 0; i < n; i++ {
		<-done
	}

	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(lines) != n {
		t.Fatalf("got %d lines, want %d (writes interleaved within a line)", len(lines), n)
	}
	for i, line := range lines {
		var anyJSON map[string]any
		if err := json.Unmarshal([]byte(line), &anyJSON); err != nil {
			t.Errorf("line %d corrupt: %v", i, err)
		}
	}
}
