package yahoo

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

type Bar struct {
	Time     time.Time `json:"time"`
	Open     float64   `json:"open"`
	High     float64   `json:"high"`
	Low      float64   `json:"low"`
	Close    float64   `json:"close"`
	AdjClose *float64  `json:"adj_close,omitempty"`
	Volume   int64     `json:"volume"`
}

type Dividend struct {
	Time   time.Time `json:"time"`
	Amount float64   `json:"amount"`
}

type Split struct {
	Time        time.Time `json:"time"`
	Numerator   float64   `json:"numerator"`
	Denominator float64   `json:"denominator"`
}

type Actions struct {
	Dividends []Dividend `json:"dividends"`
	Splits    []Split    `json:"splits"`
}

type TickerResult struct {
	Symbol   string    `json:"symbol"`
	Interval string    `json:"interval"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	Bars     []Bar     `json:"bars"`
	Actions  *Actions  `json:"actions,omitempty"`
}

type ChartResponse struct {
	Chart struct {
		Result []ChartResult `json:"result"`
		Error  *ChartError   `json:"error"`
	} `json:"chart"`
}

type ChartResult struct {
	Meta       ChartMeta       `json:"meta"`
	Timestamp  []int64         `json:"timestamp"`
	Events     *ChartEvents    `json:"events,omitempty"`
	Indicators ChartIndicators `json:"indicators"`
}

type ChartMeta struct {
	Symbol               string `json:"symbol"`
	Currency             string `json:"currency"`
	ExchangeTimezoneName string `json:"exchangeTimezoneName"`
	DataGranularity      string `json:"dataGranularity"`
}

type ChartEvents struct {
	Dividends map[string]chartDividend `json:"dividends"`
	Splits    map[string]chartSplit    `json:"splits"`
}

type chartDividend struct {
	Amount float64 `json:"amount"`
	Date   int64   `json:"date"`
}

type chartSplit struct {
	Date        int64   `json:"date"`
	Numerator   float64 `json:"numerator"`
	Denominator float64 `json:"denominator"`
	SplitRatio  string  `json:"splitRatio"`
}

type ChartIndicators struct {
	Quote []struct {
		Open   []*float64 `json:"open"`
		High   []*float64 `json:"high"`
		Low    []*float64 `json:"low"`
		Close  []*float64 `json:"close"`
		Volume []*int64   `json:"volume"`
	} `json:"quote"`
	AdjClose []struct {
		AdjClose []*float64 `json:"adjclose"`
	} `json:"adjclose"`
}

type ChartError struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}

func (e *ChartError) Error() string {
	return fmt.Sprintf("yahoo chart error %s: %s", e.Code, e.Description)
}

type FlattenOptions struct {
	IncludeAdjClose bool
	IncludeActions  bool
}

func Flatten(resp *ChartResponse, opts FlattenOptions) (*TickerResult, error) {
	if resp == nil {
		return nil, errors.New("yahoo: nil response")
	}
	if resp.Chart.Error != nil {
		return nil, resp.Chart.Error
	}
	if len(resp.Chart.Result) == 0 {
		return nil, errors.New("yahoo: empty result")
	}

	r := resp.Chart.Result[0]
	if len(r.Indicators.Quote) == 0 {
		return nil, errors.New("yahoo: missing indicators.quote")
	}
	q := r.Indicators.Quote[0]

	var adj []*float64
	if len(r.Indicators.AdjClose) > 0 {
		adj = r.Indicators.AdjClose[0].AdjClose
	}

	bars := make([]Bar, 0, len(r.Timestamp))
	for i, ts := range r.Timestamp {
		// Skip bars where any OHLCV component is null — Yahoo emits these for
		// non-trading minutes inside the requested window.
		if i >= len(q.Open) || q.Open[i] == nil || q.High[i] == nil ||
			q.Low[i] == nil || q.Close[i] == nil || q.Volume[i] == nil {
			continue
		}
		b := Bar{
			Time:   time.Unix(ts, 0).UTC(),
			Open:   *q.Open[i],
			High:   *q.High[i],
			Low:    *q.Low[i],
			Close:  *q.Close[i],
			Volume: *q.Volume[i],
		}
		if opts.IncludeAdjClose && i < len(adj) && adj[i] != nil {
			v := *adj[i]
			b.AdjClose = &v
		}
		bars = append(bars, b)
	}

	out := &TickerResult{
		Symbol:   r.Meta.Symbol,
		Interval: r.Meta.DataGranularity,
		Bars:     bars,
	}
	if len(bars) > 0 {
		out.Start = bars[0].Time
		out.End = bars[len(bars)-1].Time
	}

	if opts.IncludeActions && r.Events != nil {
		out.Actions = collectActions(r.Events)
	}

	return out, nil
}

func collectActions(ev *ChartEvents) *Actions {
	a := &Actions{
		Dividends: make([]Dividend, 0, len(ev.Dividends)),
		Splits:    make([]Split, 0, len(ev.Splits)),
	}
	for _, d := range ev.Dividends {
		a.Dividends = append(a.Dividends, Dividend{
			Time:   time.Unix(d.Date, 0).UTC(),
			Amount: d.Amount,
		})
	}
	for _, s := range ev.Splits {
		a.Splits = append(a.Splits, Split{
			Time:        time.Unix(s.Date, 0).UTC(),
			Numerator:   s.Numerator,
			Denominator: s.Denominator,
		})
	}
	sort.Slice(a.Dividends, func(i, j int) bool { return a.Dividends[i].Time.Before(a.Dividends[j].Time) })
	sort.Slice(a.Splits, func(i, j int) bool { return a.Splits[i].Time.Before(a.Splits[j].Time) })
	return a
}
