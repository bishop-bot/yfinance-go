package yahoo

import (
	"encoding/json"
	"testing"
	"time"
)

// fixtureChartResponse returns a representative Yahoo v8/finance/chart JSON
// payload with two daily bars, an embedded dividend, an embedded split, and
// adjusted-close data. Timestamps are seconds since epoch in UTC.
func fixtureChartResponse(t *testing.T) []byte {
	t.Helper()
	return []byte(`{
      "chart": {
        "result": [{
          "meta": {
            "symbol": "AAPL",
            "currency": "USD",
            "exchangeTimezoneName": "America/New_York",
            "dataGranularity": "1d"
          },
          "timestamp": [1704207600, 1704294000, 1704380400],
          "events": {
            "dividends": {
              "1707231600": {"amount": 0.24, "date": 1707231600}
            },
            "splits": {
              "1598880600": {"date": 1598880600, "numerator": 4, "denominator": 1, "splitRatio": "4:1"}
            }
          },
          "indicators": {
            "quote": [{
              "open":   [185.50, 186.10, null],
              "high":   [186.50, 187.60, null],
              "low":    [184.50, 185.20, null],
              "close":  [185.74, 187.10, null],
              "volume": [50000000, 48000000, null]
            }],
            "adjclose": [{
              "adjclose": [184.91, 186.27, null]
            }]
          }
        }],
        "error": null
      }
    }`)
}

func TestFlatten_HappyPathDailyWithAdjCloseAndActions(t *testing.T) {
	var resp ChartResponse
	if err := json.Unmarshal(fixtureChartResponse(t), &resp); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}

	got, err := Flatten(&resp, FlattenOptions{IncludeAdjClose: true, IncludeActions: true})
	if err != nil {
		t.Fatalf("Flatten returned error: %v", err)
	}

	if got.Symbol != "AAPL" {
		t.Errorf("Symbol = %q, want %q", got.Symbol, "AAPL")
	}
	if got.Interval != "1d" {
		t.Errorf("Interval = %q, want %q", got.Interval, "1d")
	}

	// Bars: third entry has all-null values and must be dropped.
	if len(got.Bars) != 2 {
		t.Fatalf("len(Bars) = %d, want 2 (third entry has nulls and should be skipped)", len(got.Bars))
	}

	first := got.Bars[0]
	wantTime := time.Unix(1704207600, 0).UTC()
	if !first.Time.Equal(wantTime) {
		t.Errorf("Bars[0].Time = %s, want %s", first.Time, wantTime)
	}
	if first.Open != 185.50 || first.High != 186.50 || first.Low != 184.50 || first.Close != 185.74 {
		t.Errorf("Bars[0] OHLC mismatch: %+v", first)
	}
	if first.Volume != 50000000 {
		t.Errorf("Bars[0].Volume = %d, want 50000000", first.Volume)
	}
	if first.AdjClose == nil || *first.AdjClose != 184.91 {
		t.Errorf("Bars[0].AdjClose = %v, want 184.91", first.AdjClose)
	}

	// Actions populated because IncludeActions=true.
	if got.Actions == nil {
		t.Fatal("Actions = nil, want populated")
	}
	if len(got.Actions.Dividends) != 1 {
		t.Fatalf("len(Dividends) = %d, want 1", len(got.Actions.Dividends))
	}
	if got.Actions.Dividends[0].Amount != 0.24 {
		t.Errorf("Dividend amount = %v, want 0.24", got.Actions.Dividends[0].Amount)
	}
	if len(got.Actions.Splits) != 1 {
		t.Fatalf("len(Splits) = %d, want 1", len(got.Actions.Splits))
	}
	if got.Actions.Splits[0].Numerator != 4 || got.Actions.Splits[0].Denominator != 1 {
		t.Errorf("Split = %+v, want 4:1", got.Actions.Splits[0])
	}
}

func TestFlatten_OmitsActionsWhenNotRequested(t *testing.T) {
	var resp ChartResponse
	if err := json.Unmarshal(fixtureChartResponse(t), &resp); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}

	got, err := Flatten(&resp, FlattenOptions{IncludeActions: false})
	if err != nil {
		t.Fatalf("Flatten returned error: %v", err)
	}
	if got.Actions != nil {
		t.Errorf("Actions = %+v, want nil when IncludeActions=false", got.Actions)
	}
}

func TestFlatten_OmitsAdjCloseWhenNotRequested(t *testing.T) {
	var resp ChartResponse
	if err := json.Unmarshal(fixtureChartResponse(t), &resp); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}

	got, err := Flatten(&resp, FlattenOptions{IncludeAdjClose: false})
	if err != nil {
		t.Fatalf("Flatten returned error: %v", err)
	}
	for i, b := range got.Bars {
		if b.AdjClose != nil {
			t.Errorf("Bars[%d].AdjClose = %v, want nil when IncludeAdjClose=false", i, b.AdjClose)
		}
	}
}

func TestFlatten_OptInAdjClose(t *testing.T) {
	var resp ChartResponse
	if err := json.Unmarshal(fixtureChartResponse(t), &resp); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}
	got, err := Flatten(&resp, FlattenOptions{IncludeAdjClose: true})
	if err != nil {
		t.Fatalf("Flatten returned error: %v", err)
	}
	if got.Bars[0].AdjClose == nil {
		t.Error("AdjClose = nil, want set when IncludeAdjClose=true")
	}
}

func TestFlatten_ReturnsErrorWhenChartErrorPresent(t *testing.T) {
	body := []byte(`{"chart":{"result":null,"error":{"code":"Not Found","description":"No data found, symbol may be delisted"}}}`)
	var resp ChartResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	_, err := Flatten(&resp, FlattenOptions{})
	if err == nil {
		t.Fatal("expected error for chart.error payload, got nil")
	}
}

func TestFlatten_EmptyResultIsError(t *testing.T) {
	body := []byte(`{"chart":{"result":[],"error":null}}`)
	var resp ChartResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	_, err := Flatten(&resp, FlattenOptions{})
	if err == nil {
		t.Fatal("expected error for empty result, got nil")
	}
}
