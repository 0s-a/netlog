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
	if err := validateFilterFlags(f, true); err != nil {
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
			groupBy, err := report.ParseGroupBy(by)
			if err != nil {
				return usageErr(err)
			}
			if groupBy != "" {
				if groupBy != "hour" {
					return usageErr(fmt.Errorf("--by on today only supports 'h'/'hour', got %q", by))
				}
				format, err := resolveFormat(cmd, opts)
				if err != nil {
					return err
				}
				if err := validateFilterFlags(f, true); err != nil {
					return err
				}
				store, err := openDB(cmd, opts)
				if err != nil {
					return err
				}
				defer store.Close()

				tl, err := report.QueryTimeline(cmd.Context(), store.DB(), report.TodayPeriod(nowFn()), groupBy, report.QueryOptions{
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

	registerFilterFlags(cmd, &f, true)
	cmd.Flags().StringVar(&by, "by", "", "aggregate timeline by 'h'/'hour'")
	cmd.Flags().BoolVarP(&chart, "chart", "c", false, "include percentage share or trend bars in output")
	_ = cmd.RegisterFlagCompletionFunc("by", completeFixedValues("h", "hour"))
	return cmd
}

func newReportCmd(nowFn func() time.Time, out io.Writer, opts *rootOptions) *cobra.Command {
	var t timeOptions
	var f filterOptions
	var chart bool
	var by string

	cmd := &cobra.Command{
		Use:     "report [when]",
		Aliases: []string{"r"},
		Short:   "Report network usage for any period or time unit (default: today)",
		Example: `  netlog r 7d -c                # Last 7 days with chart
  netlog r month --by d         # Daily breakdown of this month
  netlog r 2026-W51 --by h      # Hourly breakdown of ISO week 51`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeTimeSpecs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := resolveFormat(cmd, opts)
			if err != nil {
				return err
			}
			groupBy, err := report.ParseGroupBy(by)
			if err != nil {
				return usageErr(err)
			}
			if err := validateFilterFlags(f, true); err != nil {
				return err
			}
			whenArg := ""
			if len(args) == 1 {
				whenArg = args[0]
			}
			if err := validateTimeArgs(cmd, nowFn, t, whenArg); err != nil {
				return err
			}

			store, err := openDB(cmd, opts)
			if err != nil {
				return err
			}
			defer store.Close()

			period, sessionID, err := resolveTimeArgs(cmd, nowFn, store, t, whenArg)
			if err != nil {
				return err
			}

			qOpts := report.QueryOptions{
				Limit:     f.Limit,
				Iface:     f.Iface,
				Scope:     f.Scope,
				Proto:     f.Proto,
				SortBy:    f.SortBy,
				SessionID: sessionID,
			}
			if groupBy != "" {
				tl, err := report.QueryTimeline(cmd.Context(), store.DB(), period, groupBy, qOpts)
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

	registerTimeFlags(cmd, &t)
	registerFilterFlags(cmd, &f, true)
	cmd.Flags().StringVar(&by, "by", "", "aggregate timeline by h/hour, d/day, w/week, or m/month")
	cmd.Flags().BoolVarP(&chart, "chart", "c", false, "include percentage share or trend bars in output")
	_ = cmd.RegisterFlagCompletionFunc("by", completeFixedValues("h", "d", "w", "m"))

	return cmd
}
