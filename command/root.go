package command

import (
	"time"

	"github.com/spf13/cobra"
)

type globalFlags struct {
	timeout   time.Duration
	userAgent string
	verbose   bool
}

var global globalFlags

func newRootCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:          "yfinance",
		Short:        "Download financial market data from Yahoo! Finance",
		Long:         "yfinance is a CLI for downloading market data from Yahoo! Finance.",
		SilenceUsage: true,
	}

	cmd.PersistentFlags().DurationVar(&global.timeout, "timeout", 30*time.Second, "per-request HTTP timeout")
	cmd.PersistentFlags().StringVar(&global.userAgent, "user-agent", "yfinance-go/0.1", "User-Agent header sent to Yahoo")
	cmd.PersistentFlags().BoolVarP(&global.verbose, "verbose", "v", false, "verbose logging to stderr")

	cmd.AddCommand(newDownloadCmd())
	return cmd
}

func Execute() error {
	return newRootCmd().Execute()
}
