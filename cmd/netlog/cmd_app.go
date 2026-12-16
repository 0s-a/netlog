package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/husam/netlog/internal/report"
	"github.com/spf13/cobra"
)

func newAppCmd(nowFn func() time.Time, out io.Writer, opts *rootOptions) *cobra.Command {
	var days int = 7
	var from string
	var to string
	var last string
	var by string = "day"
	var f filterOptions
	var chart bool

	cmd := &cobra.Command{
		Use:   "app <name>",
		Short: "Report detailed hourly or daily usage for a specific application",
		Args:  cobra.ExactArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			store, err := openDB(cmd, opts)
			if err != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			defer store.Close()

			names, err := report.ListAppNames(cmd.Context(), store.DB())
			if err != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			var matches []string
			for _, name := range names {
				if strings.HasPrefix(name, toComplete) {
					matches = append(matches, name)
				}
			}
			return matches, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			appName := args[0]

			format, err := resolveFormat(cmd, opts)
			if err != nil {
				return err
			}

			if by != "hour" && by != "day" {
				return usageErr(fmt.Errorf("--by must be 'hour' or 'day', got %q", by))
			}

			hasRange := from != "" || to != ""
			hasLast := last != ""
			if hasRange && hasLast {
				return usageErr(fmt.Errorf("specify only one of --last or --from/--to"))
			}
			if (from != "") != (to != "") {
				return usageErr(fmt.Errorf("both --from and --to are required together"))
			}

			now := nowFn()
			loc := now.Location()
			var period report.Period
			if hasRange {
				period, err = report.DateRangePeriod(from, to, loc)
			} else if hasLast {
				period, err = report.LastPeriod(now, last)
			} else {
				period, err = report.DaysPeriod(now, days)
			}
			if err != nil {
				return usageErr(err)
			}

			store, err := openDB(cmd, opts)
			if err != nil {
				return err
			}
			defer store.Close()

			appRep, err := report.QueryAppWithFilters(cmd.Context(), store.DB(), appName, period, by, f.Iface, f.Scope, f.Proto)
			if err != nil {
				return usageErrIfValidation(err)
			}

			return report.WriteAppWithOptions(out, appRep, format, resolveFormatOptions(out, opts, chart))
		},
	}

	cmd.Flags().IntVar(&days, "days", 7, "report over the last N days")
	cmd.Flags().StringVar(&from, "from", "", "start date for custom range (YYYY-MM-DD)")
	cmd.Flags().StringVar(&to, "to", "", "end date for custom range (YYYY-MM-DD)")
	cmd.Flags().StringVar(&last, "last", "", "relative lookback duration (e.g. 24h, 7d, 30d)")
	cmd.Flags().StringVar(&by, "by", "day", "grouping interval ('hour' or 'day')")
	addFilterFlags(cmd, &f, false)
	cmd.Flags().BoolVarP(&chart, "chart", "c", false, "include trend bars in table output")
	_ = cmd.RegisterFlagCompletionFunc("by", completeFixedValues("hour", "day"))

	return cmd
}
