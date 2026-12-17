package main

import (
	"io"
	"strings"
	"time"

	"github.com/husam/netlog/internal/report"
	"github.com/spf13/cobra"
)

func newAppCmd(nowFn func() time.Time, out io.Writer, opts *rootOptions) *cobra.Command {
	var t timeOptions
	var f filterOptions
	var by string
	var chart bool

	cmd := &cobra.Command{
		Use:     "app <name> [when]",
		Aliases: []string{"a"},
		Short:   "Detailed usage timeline for a single application (default: today)",
		Example: `  netlog a firefox -b           # Firefox usage since boot
  netlog a firefox 2w --by d    # Daily Firefox usage for last 2 weeks`,
		Args: cobra.RangeArgs(1, 2),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 1 {
				return completeTimeSpecs(cmd, nil, toComplete)
			}
			if len(args) > 1 {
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
			whenArg := ""
			if len(args) == 2 {
				whenArg = args[1]
			}

			format, err := resolveFormat(cmd, opts)
			if err != nil {
				return err
			}

			groupBy, err := report.ParseGroupBy(by)
			if err != nil {
				return usageErr(err)
			}
			if err := validateFilterFlags(f, false); err != nil {
				return err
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

			appRep, err := report.QueryAppWithOptions(cmd.Context(), store.DB(), appName, period, groupBy, report.QueryOptions{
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

	registerTimeFlags(cmd, &t)
	cmd.Flags().StringVar(&by, "by", "day", "grouping interval (h/hour, d/day, w/week, m/month)")
	registerFilterFlags(cmd, &f, false)
	cmd.Flags().BoolVarP(&chart, "chart", "c", false, "include trend bars in table output")
	_ = cmd.RegisterFlagCompletionFunc("by", completeFixedValues("h", "d", "w", "m"))

	return cmd
}
