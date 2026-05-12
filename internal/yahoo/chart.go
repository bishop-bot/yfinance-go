package yahoo

import (
	"fmt"
	"net/url"
	"strconv"
	"time"
)

const chartHost = "https://query1.finance.yahoo.com"

var validIntervals = map[string]struct{}{
	"1m": {}, "2m": {}, "5m": {}, "15m": {}, "30m": {}, "60m": {}, "90m": {},
	"1h": {},
	"1d": {}, "5d": {}, "1wk": {}, "1mo": {}, "3mo": {},
}

// intervalMaxRange caps the per-request window for fine-grained intervals.
// Values match Yahoo's documented limits as of 2026-01.
var intervalMaxRange = map[string]time.Duration{
	"1m":  7 * 24 * time.Hour,
	"2m":  60 * 24 * time.Hour,
	"5m":  60 * 24 * time.Hour,
	"15m": 60 * 24 * time.Hour,
	"30m": 60 * 24 * time.Hour,
	"60m": 730 * 24 * time.Hour,
	"90m": 60 * 24 * time.Hour,
	"1h":  730 * 24 * time.Hour,
}

func ValidateInterval(interval string) error {
	if _, ok := validIntervals[interval]; !ok {
		return fmt.Errorf("invalid interval %q", interval)
	}
	return nil
}

func ValidateRange(interval string, start, end time.Time) error {
	if !start.Before(end) {
		return fmt.Errorf("start (%s) must be before end (%s)", start, end)
	}
	max, capped := intervalMaxRange[interval]
	if !capped {
		return nil
	}
	if end.Sub(start) > max {
		return fmt.Errorf("interval %q is capped at %s per request; got %s", interval, max, end.Sub(start))
	}
	return nil
}

type ChartRequest struct {
	Symbol          string
	Start           time.Time
	End             time.Time
	Interval        string
	IncludeAdjClose bool
	IncludeActions  bool
	Crumb           string
}

func BuildChartURL(req ChartRequest) (string, error) {
	return buildChartURL(chartHost, req)
}

func buildChartURL(host string, req ChartRequest) (string, error) {
	if req.Symbol == "" {
		return "", fmt.Errorf("symbol is required")
	}
	if err := ValidateInterval(req.Interval); err != nil {
		return "", err
	}
	if err := ValidateRange(req.Interval, req.Start, req.End); err != nil {
		return "", err
	}

	u, err := url.Parse(host + "/v8/finance/chart/" + url.PathEscape(req.Symbol))
	if err != nil {
		return "", err
	}
	q := url.Values{}
	q.Set("period1", strconv.FormatInt(req.Start.Unix(), 10))
	q.Set("period2", strconv.FormatInt(req.End.Unix(), 10))
	q.Set("interval", req.Interval)
	if req.IncludeActions {
		q.Set("events", "div,split")
	}
	if req.IncludeAdjClose {
		q.Set("includeAdjustedClose", "true")
	}
	if req.Crumb != "" {
		q.Set("crumb", req.Crumb)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}
