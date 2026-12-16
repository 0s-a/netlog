package main

import (
	"fmt"
	"io"
	"time"

	"github.com/husam/netlog/internal/report"
	"github.com/spf13/cobra"
)

func newAppCmd(nowFn func() time.Time, out io.Writer, opts *rootOptions) *cobra.Command {
	var days int = 7
	var from string
	var to string
	var by string = "day"
	var iface string
	var scope string
	var proto string
	var chart bool

	cmd := &cobra.Command{
		Use:   "app [appName]",
		Short: "Report detailed network usage for a specific application",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			appName := args[0]

			format, err := resolveFormat(opts)
			if err != nil {
				return err
			}

			if by != "hour" && by != "day" {
				return fmt.Errorf("--by must be 'hour' or 'day', got %q", by)
			}

			hasRange := from != "" || to != ""
			if (from != "") != (to != "") {
				return fmt.Errorf("both --from and --to are required together")
			}

			now := nowFn()
			loc := now.Location()
			var period report.Period
			if hasRange {
				period, err = report.DateRangePeriod(from, to, loc)
			} else {
				period, err = report.DaysPeriod(now, days)
			}
			if err != nil {
				return err
			}

			store, err := openDB(cmd, opts)
			if err != nil {
				return err
			}
			defer store.Close()

			appRep, err := report.QueryAppWithFilters(cmd.Context(), store.DB(), appName, period, by, iface, scope, proto)
			if err != nil {
				return err
			}

			return report.WriteAppWithOptions(out, appRep, format, report.FormatOptions{
				RawBytes: opts.RawBytes,
				Chart:    chart,
			})
		},
	}

	cmd.Flags().IntVar(&days, "days", 7, "report over the last N days")
	cmd.Flags().StringVar(&from, "from", "", "start date for custom range (YYYY-MM-DD)")
	cmd.Flags().StringVar(&to, "to", "", "end date for custom range (YYYY-MM-DD)")
	cmd.Flags().StringVar(&by, "by", "day", "grouping interval ('hour' or 'day')")
	cmd.Flags().StringVar(&iface, "iface", "", "filter by network interface name (e.g. wlan0, eth0)")
	cmd.Flags().StringVar(&scope, "scope", "wan", "traffic scope: wan, lan, or all")
	cmd.Flags().StringVar(&proto, "proto", "all", "protocol filter: tcp, udp, or all")
	cmd.Flags().BoolVar(&chart, "chart", false, "include trend bars in table output")

	return cmd
}
