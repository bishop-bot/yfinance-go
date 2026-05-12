package yahoo

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestValidateInterval(t *testing.T) {
	cases := []struct {
		interval string
		ok       bool
	}{
		{"1m", true}, {"2m", true}, {"5m", true}, {"15m", true},
		{"30m", true}, {"60m", true}, {"90m", true}, {"1h", true},
		{"1d", true}, {"5d", true}, {"1wk", true}, {"1mo", true}, {"3mo", true},
		{"", false}, {"4m", false}, {"daily", false}, {"1y", false},
	}
	for _, c := range cases {
		err := ValidateInterval(c.interval)
		if c.ok && err != nil {
			t.Errorf("ValidateInterval(%q) returned %v, want nil", c.interval, err)
		}
		if !c.ok && err == nil {
			t.Errorf("ValidateInterval(%q) returned nil, want error", c.interval)
		}
	}
}

func TestValidateRange_DailyAllowsLongWindow(t *testing.T) {
	start := time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := ValidateRange("1d", start, end); err != nil {
		t.Errorf("daily 15-year range returned %v, want nil", err)
	}
}

func TestValidateRange_OneMinuteCappedAtSevenDays(t *testing.T) {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(8 * 24 * time.Hour)
	err := ValidateRange("1m", start, end)
	if err == nil {
		t.Fatal("8-day window for 1m interval should error")
	}
	if !strings.Contains(err.Error(), "1m") {
		t.Errorf("error should mention interval %q, got: %v", "1m", err)
	}
}

func TestValidateRange_OneMinuteAllowsSevenDays(t *testing.T) {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(7 * 24 * time.Hour)
	if err := ValidateRange("1m", start, end); err != nil {
		t.Errorf("7-day window for 1m should pass, got: %v", err)
	}
}

func TestValidateRange_HourlyAllows730Days(t *testing.T) {
	start := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(730 * 24 * time.Hour)
	if err := ValidateRange("1h", start, end); err != nil {
		t.Errorf("730-day window for 1h should pass, got: %v", err)
	}
}

func TestValidateRange_StartAfterEndIsError(t *testing.T) {
	end := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	start := end.Add(time.Hour)
	if err := ValidateRange("1d", start, end); err == nil {
		t.Error("start after end should error")
	}
}

func TestBuildChartURL_IncludesAllParams(t *testing.T) {
	start := time.Date(2024, 1, 2, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC)
	req := ChartRequest{
		Symbol:          "AAPL",
		Start:           start,
		End:             end,
		Interval:        "1d",
		IncludeActions:  true,
		IncludeAdjClose: true,
		Crumb:           "abc123",
	}

	raw, err := BuildChartURL(req)
	if err != nil {
		t.Fatalf("BuildChartURL: %v", err)
	}

	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if u.Host != "query1.finance.yahoo.com" {
		t.Errorf("Host = %q, want query1.finance.yahoo.com", u.Host)
	}
	if !strings.HasSuffix(u.Path, "/v8/finance/chart/AAPL") {
		t.Errorf("Path = %q, want suffix /v8/finance/chart/AAPL", u.Path)
	}

	q := u.Query()
	if q.Get("period1") != "1704153600" {
		t.Errorf("period1 = %q, want 1704153600", q.Get("period1"))
	}
	if q.Get("period2") != "1735603200" {
		t.Errorf("period2 = %q, want 1735603200", q.Get("period2"))
	}
	if q.Get("interval") != "1d" {
		t.Errorf("interval = %q, want 1d", q.Get("interval"))
	}
	if q.Get("events") != "div,split" {
		t.Errorf("events = %q, want div,split", q.Get("events"))
	}
	if q.Get("includeAdjustedClose") != "true" {
		t.Errorf("includeAdjustedClose = %q, want true", q.Get("includeAdjustedClose"))
	}
	if q.Get("crumb") != "abc123" {
		t.Errorf("crumb = %q, want abc123", q.Get("crumb"))
	}
}

func TestBuildChartURL_OmitsActionsAndAdjCloseWhenNotRequested(t *testing.T) {
	req := ChartRequest{
		Symbol:   "MSFT",
		Start:    time.Now().Add(-time.Hour),
		End:      time.Now(),
		Interval: "1d",
	}
	raw, err := BuildChartURL(req)
	if err != nil {
		t.Fatalf("BuildChartURL: %v", err)
	}
	u, _ := url.Parse(raw)
	q := u.Query()
	if q.Get("events") != "" {
		t.Errorf("events should be empty when IncludeActions=false, got %q", q.Get("events"))
	}
	if q.Get("includeAdjustedClose") != "" {
		t.Errorf("includeAdjustedClose should be empty when IncludeAdjClose=false, got %q", q.Get("includeAdjustedClose"))
	}
}

func TestBuildChartURL_RejectsInvalidInterval(t *testing.T) {
	req := ChartRequest{Symbol: "AAPL", Start: time.Now().Add(-time.Hour), End: time.Now(), Interval: "bogus"}
	if _, err := BuildChartURL(req); err == nil {
		t.Error("BuildChartURL should reject invalid interval")
	}
}

func TestBuildChartURL_RejectsEmptySymbol(t *testing.T) {
	req := ChartRequest{Symbol: "", Start: time.Now().Add(-time.Hour), End: time.Now(), Interval: "1d"}
	if _, err := BuildChartURL(req); err == nil {
		t.Error("BuildChartURL should reject empty symbol")
	}
}
