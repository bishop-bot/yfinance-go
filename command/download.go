package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
	"golang.org/x/time/rate"

	"github.com/bishop-bot/yfinance-go/internal/output"
	"github.com/bishop-bot/yfinance-go/internal/yahoo"
)

const isoDate = "2006-01-02"

type downloadFlags struct {
	start      string
	end        string
	interval   string
	workers    int
	autoAdjust bool
	actions    bool
	output     string
}

type downloadParams struct {
	Tickers    []string
	Start      time.Time
	End        time.Time
	Interval   string
	Workers    int
	AutoAdjust bool
	Actions    bool
}

// chartFetcher is the subset of *yahoo.Client that runDownload needs.
// Defined here so tests can inject a fake without standing up an HTTP server.
type chartFetcher interface {
	Chart(ctx context.Context, req yahoo.ChartRequest) (*yahoo.ChartResponse, error)
}

func newDownloadCmd() *cobra.Command {
	var f downloadFlags

	cmd := &cobra.Command{
		Use:   "download TICKER [TICKER...]",
		Short: "Download historical market data for one or more tickers",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			start, end, err := parseDates(f.start, f.end, time.Now().UTC())
			if err != nil {
				return err
			}
			if err := yahoo.ValidateInterval(f.interval); err != nil {
				return err
			}
			if err := yahoo.ValidateRange(f.interval, start, end); err != nil {
				return err
			}

			out, closer, err := openOutput(f.output)
			if err != nil {
				return err
			}
			defer closer()

			client := yahoo.NewClient(yahoo.ClientOptions{
				UserAgent:  global.userAgent,
				HTTPClient: &http.Client{Timeout: global.timeout},
			})

			return runDownload(cmd.Context(), client, out, cmd.ErrOrStderr(), downloadParams{
				Tickers:    args,
				Start:      start,
				End:        end,
				Interval:   f.interval,
				Workers:    f.workers,
				AutoAdjust: f.autoAdjust,
				Actions:    f.actions,
			})
		},
	}

	cmd.Flags().StringVar(&f.start, "start", "", "start date (YYYY-MM-DD); defaults to one year before --end")
	cmd.Flags().StringVar(&f.end, "end", "", "end date (YYYY-MM-DD); defaults to today")
	cmd.Flags().StringVar(&f.interval, "interval", "1d", "bar interval (1m,2m,5m,15m,30m,60m,90m,1h,1d,5d,1wk,1mo,3mo)")
	cmd.Flags().IntVar(&f.workers, "workers", 5, "number of concurrent fetchers")
	cmd.Flags().BoolVar(&f.autoAdjust, "auto-adjust", false, "include adjusted close")
	cmd.Flags().BoolVar(&f.actions, "actions", false, "include dividends and splits")
	cmd.Flags().StringVarP(&f.output, "output", "o", "-", "output file path; '-' for stdout")

	return cmd
}

func parseDates(start, end string, now time.Time) (time.Time, time.Time, error) {
	var s, e time.Time
	var err error

	if end == "" {
		e = now
	} else {
		e, err = time.ParseInLocation(isoDate, end, time.UTC)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid --end %q: %w", end, err)
		}
	}

	if start == "" {
		s = e.AddDate(-1, 0, 0)
	} else {
		s, err = time.ParseInLocation(isoDate, start, time.UTC)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid --start %q: %w", start, err)
		}
	}

	return s, e, nil
}

func openOutput(path string) (io.Writer, func(), error) {
	if path == "" || path == "-" {
		return os.Stdout, func() {}, nil
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, nil, err
	}
	return f, func() { f.Close() }, nil
}

// defaultRateLimit caps outbound Yahoo requests across all workers. The number
// is conservative; Yahoo will start returning 429s aggressively above ~10 rps.
const defaultRateLimit = 5.0

func runDownload(ctx context.Context, client chartFetcher, out, errOut io.Writer, p downloadParams) error {
	enc := output.NewNDJSON(out)

	workers := p.Workers
	if workers < 1 {
		workers = 1
	}
	limiter := rate.NewLimiter(rate.Limit(defaultRateLimit), workers)

	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(workers)

	var (
		mu   sync.Mutex
		errs []error
	)
	recordErr := func(sym string, err error) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(errOut, "%s: %v\n", sym, err)
		errs = append(errs, fmt.Errorf("%s: %w", sym, err))
	}

	for _, sym := range p.Tickers {
		sym := sym
		g.Go(func() error {
			if err := limiter.Wait(gctx); err != nil {
				recordErr(sym, err)
				return nil
			}
			if err := fetchOne(gctx, client, enc, sym, p); err != nil {
				recordErr(sym, err)
			}
			// Per-ticker errors must not cancel sibling goroutines, so we
			// always return nil and surface failures via the aggregated slice.
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		// errgroup only sees errors we explicitly return; included for safety.
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func fetchOne(ctx context.Context, client chartFetcher, enc *output.NDJSON, sym string, p downloadParams) error {
	resp, err := client.Chart(ctx, yahoo.ChartRequest{
		Symbol:          sym,
		Start:           p.Start,
		End:             p.End,
		Interval:        p.Interval,
		IncludeAdjClose: p.AutoAdjust,
		IncludeActions:  p.Actions,
	})
	if err != nil {
		return err
	}
	result, err := yahoo.Flatten(resp, yahoo.FlattenOptions{
		IncludeAdjClose: p.AutoAdjust,
		IncludeActions:  p.Actions,
	})
	if err != nil {
		return err
	}
	return enc.Write(result)
}
