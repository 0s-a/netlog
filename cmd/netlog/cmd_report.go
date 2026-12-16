package main

import (
	"fmt"
	"io"
	"time"

	"github.com/husam/netlog/internal/report"
	"github.com/spf13/cobra"
)

func runToday(cmd *cobra.Command, nowFn func() time.Time, out io.Writer, opts *rootOptions, f filterOptions, chart bool) error {
	format, err := resolveFormat(cmd, opts)
	if err != nil {
		return err
	}

	store, err := openDB(cmd, opts)
	if err != nil {
		return err
	}
	defer store.Close()

	period := report.TodayPeriod(nowFn())
	summary, err := report.QuerySummaryWithOptions(cmd.Context(), store.DB(), period, report.QueryOptions{
		Limit:  f.Limit,
		Iface:  f.Iface,
		Scope:  f.Scope,
		Proto:  f.Proto,
		SortBy: f.SortBy,
	})
	if err != nil {
		return usageErrIfValidation(err)
	}

	return report.WriteSummaryWithOptions(out, summary, format, resolveFormatOptions(out, opts, chart))
}

func usageErrIfValidation(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if len(msg) >= 7 && msg[:7] == "invalid" {
		return usageErr(err)
	}
	return err
}

func newTodayCmd(nowFn func() time.Time, out io.Writer, opts *rootOptions) *cobra.Command {
	var f filterOptions
	var chart bool

	cmd := &cobra.Command{
		Use:   "today",
		Short: "Quick summary of today's network usage",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runToday(cmd, nowFn, out, opts, f, chart)
		},
	}

	addFilterFlags(cmd, &f, true)
	cmd.Flags().BoolVarP(&chart, "chart", "c", false, "include percentage share bars in table output")
	return cmd
}

func newReportCmd(nowFn func() time.Time, out io.Writer, opts *rootOptions) *cobra.Command {
	var days int
	var month string
	var from string
	var to string
	var last string
	var f filterOptions
	var chart bool

	cmd := &cobra.Command{
		Use:   "report",
		Short: "Report network usage over a specified time period",
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := resolveFormat(cmd, opts)
			if err != nil {
				return err
			}

			hasDays := days > 0
			hasMonth := month != ""
			hasRange := from != "" || to != ""
			hasLast := last != ""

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
			if hasLast {
				activeModes++
			}

			if activeModes > 1 {
				return usageErr(fmt.Errorf("specify only one of --days, --month, --last, or --from/--to"))
			}

			if (from != "") != (to != "") {
				return usageErr(fmt.Errorf("both --from and --to are required together"))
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
			} else if hasLast {
				period, err = report.LastPeriod(now, last)
			} else {
				period, err = report.DateRangePeriod(from, to, loc)
			}
			if err != nil {
				return usageErr(err)
			}

			store, err := openDB(cmd, opts)
			if err != nil {
				return err
			}
			defer store.Close()

			summary, err := report.QuerySummaryWithOptions(cmd.Context(), store.DB(), period, report.QueryOptions{
				Limit:  f.Limit,
				Iface:  f.Iface,
				Scope:  f.Scope,
				Proto:  f.Proto,
				SortBy: f.SortBy,
			})
			if err != nil {
				return usageErrIfValidation(err)
			}

			return report.WriteSummaryWithOptions(out, summary, format, resolveFormatOptions(out, opts, chart))
		},
	}

	cmd.Flags().IntVar(&days, "days", 0, "report over the last N days")
	cmd.Flags().StringVar(&month, "month", "", "report over a specific month (YYYY-MM)")
	cmd.Flags().StringVar(&from, "from", "", "start date for custom range (YYYY-MM-DD)")
	cmd.Flags().StringVar(&to, "to", "", "end date for custom range (YYYY-MM-DD)")
	cmd.Flags().StringVar(&last, "last", "", "relative lookback duration (e.g. 24h, 7d, 30d)")
	addFilterFlags(cmd, &f, true)
	cmd.Flags().BoolVarP(&chart, "chart", "c", false, "include percentage share bars in table output")

	return cmd
}
