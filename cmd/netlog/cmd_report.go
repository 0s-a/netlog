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
	var by string

	cmd := &cobra.Command{
		Use:   "today",
		Short: "Quick summary of today's network usage",
		RunE: func(cmd *cobra.Command, args []string) error {
			if by != "" {
				if by != "hour" {
					return usageErr(fmt.Errorf("--by on today only supports 'hour', got %q", by))
				}
				format, err := resolveFormat(cmd, opts)
				if err != nil {
					return err
				}
				store, err := openDB(cmd, opts)
				if err != nil {
					return err
				}
				defer store.Close()

				tl, err := report.QueryTimeline(cmd.Context(), store.DB(), report.TodayPeriod(nowFn()), by, report.QueryOptions{
					Iface: f.Iface,
					Scope: f.Scope,
					Proto: f.Proto,
				})
				if err != nil {
					return usageErrIfValidation(err)
				}
				return report.WriteTimelineWithOptions(out, tl, format, resolveFormatOptions(out, opts, chart))
			}
			return runToday(cmd, nowFn, out, opts, f, chart)
		},
	}

	addFilterFlags(cmd, &f, true)
	cmd.Flags().StringVar(&by, "by", "", "aggregate timeline by 'hour' instead of per-app summary")
	cmd.Flags().BoolVarP(&chart, "chart", "c", false, "include percentage share or trend bars in table output")
	_ = cmd.RegisterFlagCompletionFunc("by", completeFixedValues("hour"))
	return cmd
}

func newReportCmd(nowFn func() time.Time, out io.Writer, opts *rootOptions) *cobra.Command {
	var r rangeOptions
	var f filterOptions
	var chart bool
	var by string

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

			var sessionID *int64
			if cmd.Flags().Changed("boot") {
				sessionID, period, err = resolveSessionByOffset(cmd, nowFn(), store, r.boot)
				if err != nil {
					return err
				}
			}

			qOpts := report.QueryOptions{
				Limit:     f.Limit,
				Iface:     f.Iface,
				Scope:     f.Scope,
				Proto:     f.Proto,
				SortBy:    f.SortBy,
				SessionID: sessionID,
			}
			if by != "" {
				tl, err := report.QueryTimeline(cmd.Context(), store.DB(), period, by, qOpts)
				if err != nil {
					return usageErrIfValidation(err)
				}
				return report.WriteTimelineWithOptions(out, tl, format, resolveFormatOptions(out, opts, chart))
			}

			summary, err := report.QuerySummaryWithOptions(cmd.Context(), store.DB(), period, qOpts)
			if err != nil {
				return usageErrIfValidation(err)
			}

			return report.WriteSummaryWithOptions(out, summary, format, resolveFormatOptions(out, opts, chart))
		},
	}

	registerRangeFlags(cmd, &r, 0, true)
	addFilterFlags(cmd, &f, true)
	cmd.Flags().StringVar(&by, "by", "", "aggregate timeline by 'hour', 'day', 'week', or 'month'")
	cmd.Flags().BoolVarP(&chart, "chart", "c", false, "include percentage share or trend bars in table output")
	_ = cmd.RegisterFlagCompletionFunc("by", completeFixedValues("hour", "day", "week", "month"))

	return cmd
}
