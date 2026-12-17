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
	var r rangeOptions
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

			switch by {
			case "hour", "day", "week", "month":
			default:
				return usageErr(fmt.Errorf("--by must be 'hour', 'day', 'week', or 'month', got %q", by))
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

			appRep, err := report.QueryAppWithOptions(cmd.Context(), store.DB(), appName, period, by, report.QueryOptions{
				Iface:     f.Iface,
				Scope:     f.Scope,
				Proto:     f.Proto,
				SessionID: sessionID,
			})
			if err != nil {
				return usageErrIfValidation(err)
			}

			return report.WriteAppWithOptions(out, appRep, format, resolveFormatOptions(out, opts, chart))
		},
	}

	registerRangeFlags(cmd, &r, 7, false)
	cmd.Flags().StringVar(&by, "by", "day", "grouping interval ('hour', 'day', 'week', or 'month')")
	addFilterFlags(cmd, &f, false)
	cmd.Flags().BoolVarP(&chart, "chart", "c", false, "include trend bars in table output")
	_ = cmd.RegisterFlagCompletionFunc("by", completeFixedValues("hour", "day", "week", "month"))

	return cmd
}
