package main

import (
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
	var r rangeOptions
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

			period, err := resolveReportPeriod(cmd, nowFn, r, 7)
			if err != nil {
				return err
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

	registerRangeFlags(cmd, &r, 0, true)
	addFilterFlags(cmd, &f, true)
	cmd.Flags().BoolVarP(&chart, "chart", "c", false, "include percentage share bars in table output")

	return cmd
}
