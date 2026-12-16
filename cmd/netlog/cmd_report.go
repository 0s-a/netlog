package main

import (
	"fmt"
	"io"
	"time"

	"github.com/husam/netlog/internal/report"
	"github.com/spf13/cobra"
)

func newTodayCmd(nowFn func() time.Time, out io.Writer, opts *rootOptions) *cobra.Command {
	var limit int
	var iface string
	var scope string
	var proto string
	var chart bool

	cmd := &cobra.Command{
		Use:   "today",
		Short: "Report network usage for today",
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := resolveFormat(opts)
			if err != nil {
				return err
			}

			store, err := openDB(cmd, opts)
			if err != nil {
				return err
			}
			defer store.Close()

			period := report.TodayPeriod(nowFn())
			summary, err := report.QuerySummaryWithFilters(cmd.Context(), store.DB(), period, limit, iface, scope, proto)
			if err != nil {
				return err
			}

			return report.WriteSummaryWithOptions(out, summary, format, report.FormatOptions{
				RawBytes: opts.RawBytes,
				Chart:    chart,
			})
		},
	}

	cmd.Flags().IntVar(&limit, "limit", 0, "limit number of top apps shown")
	cmd.Flags().StringVar(&iface, "iface", "", "filter by network interface name (e.g. wlan0, eth0)")
	cmd.Flags().StringVar(&scope, "scope", "wan", "traffic scope: wan, lan, or all")
	cmd.Flags().StringVar(&proto, "proto", "all", "protocol filter: tcp, udp, or all")
	cmd.Flags().BoolVar(&chart, "chart", false, "include percentage share bars in table output")
	return cmd
}

func newReportCmd(nowFn func() time.Time, out io.Writer, opts *rootOptions) *cobra.Command {
	var days int
	var month string
	var from string
	var to string
	var limit int
	var iface string
	var scope string
	var proto string
	var chart bool

	cmd := &cobra.Command{
		Use:   "report",
		Short: "Report network usage over a specified period",
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := resolveFormat(opts)
			if err != nil {
				return err
			}

			hasDays := days > 0
			hasMonth := month != ""
			hasRange := from != "" || to != ""

			activeModes := 0
			if hasDays {
				activeModes++
			}
			if hasMonth {
				activeModes++
			}
			if hasRange {
				activeModes++
			}

			if activeModes > 1 {
				return fmt.Errorf("specify only one of --days, --month, or --from/--to")
			}

			if (from != "") != (to != "") {
				return fmt.Errorf("both --from and --to are required together")
			}

			now := nowFn()
			loc := now.Location()
			var period report.Period
			if activeModes == 0 {
				period, err = report.DaysPeriod(now, 7)
			} else if hasDays {
				period, err = report.DaysPeriod(now, days)
			} else if hasMonth {
				period, err = report.MonthPeriod(month, loc)
			} else {
				period, err = report.DateRangePeriod(from, to, loc)
			}
			if err != nil {
				return err
			}

			store, err := openDB(cmd, opts)
			if err != nil {
				return err
			}
			defer store.Close()

			summary, err := report.QuerySummaryWithFilters(cmd.Context(), store.DB(), period, limit, iface, scope, proto)
			if err != nil {
				return err
			}

			return report.WriteSummaryWithOptions(out, summary, format, report.FormatOptions{
				RawBytes: opts.RawBytes,
				Chart:    chart,
			})
		},
	}

	cmd.Flags().IntVar(&days, "days", 0, "report over the last N days")
	cmd.Flags().StringVar(&month, "month", "", "report over a specific month (YYYY-MM)")
	cmd.Flags().StringVar(&from, "from", "", "start date for custom range (YYYY-MM-DD)")
	cmd.Flags().StringVar(&to, "to", "", "end date for custom range (YYYY-MM-DD)")
	cmd.Flags().IntVar(&limit, "limit", 0, "limit number of top apps shown")
	cmd.Flags().StringVar(&iface, "iface", "", "filter by network interface name (e.g. wlan0, eth0)")
	cmd.Flags().StringVar(&scope, "scope", "wan", "traffic scope: wan, lan, or all")
	cmd.Flags().StringVar(&proto, "proto", "all", "protocol filter: tcp, udp, or all")
	cmd.Flags().BoolVar(&chart, "chart", false, "include percentage share bars in table output")

	return cmd
}
