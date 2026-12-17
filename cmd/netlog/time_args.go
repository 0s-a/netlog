package main

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/husam/netlog/internal/report"
	"github.com/husam/netlog/internal/storage"
	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

type filterOptions struct {
	Iface  string
	Scope  string
	Proto  string
	Limit  int
	SortBy string
}

type timeOptions struct {
	from   string
	to     string
	boot   string
	days   int
	month  string
	last   string
	period string
}

type stringFlagValue struct {
	target *string
}

func (s *stringFlagValue) String() string   { return *s.target }
func (s *stringFlagValue) Set(v string) error { *s.target = v; return nil }
func (s *stringFlagValue) Type() string     { return "offset" }

func currentBootTime(now time.Time) time.Time {
	var si unix.Sysinfo_t
	if err := unix.Sysinfo(&si); err != nil {
		return time.Time{}
	}
	return storage.BootTimeFromUptime(now, int64(si.Uptime))
}

func registerFilterFlags(cmd *cobra.Command, f *filterOptions, withLimitAndSort bool) {
	cmd.Flags().StringVarP(&f.Iface, "iface", "i", "", "filter by network interface (e.g. wlan0, eth0)")
	cmd.Flags().StringVarP(&f.Scope, "scope", "s", "all", "traffic scope: all, wan, or lan")
	cmd.Flags().StringVarP(&f.Proto, "proto", "p", "all", "protocol filter: all, tcp, or udp")
	if withLimitAndSort {
		cmd.Flags().IntVarP(&f.Limit, "limit", "n", 0, "limit number of rows shown")
		cmd.Flags().StringVarP(&f.SortBy, "sort", "o", "total", "sort order: total, rx, tx, or name")
		_ = cmd.RegisterFlagCompletionFunc("sort", completeFixedValues("total", "rx", "tx", "name"))
	}
	_ = cmd.RegisterFlagCompletionFunc("iface", completeInterfaces)
	_ = cmd.RegisterFlagCompletionFunc("scope", completeFixedValues("all", "wan", "lan"))
	_ = cmd.RegisterFlagCompletionFunc("proto", completeFixedValues("all", "tcp", "udp"))
}

func registerTimeFlags(cmd *cobra.Command, t *timeOptions) {
	cmd.Flags().StringVar(&t.from, "from", "", "start date/time (e.g. 2026-12-01, month, week, boot)")
	cmd.Flags().StringVar(&t.to, "to", "", "end date/time (defaults to now if omitted with --from)")
	bootFlag := cmd.Flags().VarPF(&stringFlagValue{target: &t.boot}, "boot", "b", "filter by device boot session (0 = current, -1 = previous)")
	bootFlag.NoOptDefVal = "0"

	// Hidden legacy flags for backwards compatibility with existing scripts.
	cmd.Flags().IntVar(&t.days, "days", 0, "report over the last N days")
	cmd.Flags().StringVar(&t.month, "month", "", "report over a specific month (YYYY-MM)")
	cmd.Flags().StringVar(&t.last, "last", "", "relative lookback duration")
	cmd.Flags().StringVar(&t.period, "period", "", "named period")
	for _, hidden := range []string{"days", "month", "last", "period"} {
		_ = cmd.Flags().MarkHidden(hidden)
	}
}

func validateFilterFlags(f filterOptions, withSort bool) error {
	switch f.Scope {
	case "", "all", "wan", "lan":
	default:
		return usageErr(fmt.Errorf("invalid --scope %q: must be 'all', 'wan', or 'lan'", f.Scope))
	}
	switch f.Proto {
	case "", "all", "tcp", "udp":
	default:
		return usageErr(fmt.Errorf("invalid --proto %q: must be 'all', 'tcp', or 'udp'", f.Proto))
	}
	if withSort {
		switch f.SortBy {
		case "", "total", "rx", "tx", "name":
		default:
			return usageErr(fmt.Errorf("invalid --sort %q: must be 'total', 'rx', 'tx', or 'name'", f.SortBy))
		}
	}
	return nil
}

func parseBootOffset(offsetStr string) (int, error) {
	if strings.TrimSpace(offsetStr) == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(offsetStr))
	if err != nil || n > 0 {
		return 0, usageErr(fmt.Errorf("invalid boot session offset %q: must be <= 0 (e.g. 0, -1, -2)", offsetStr))
	}
	return n, nil
}

// validateTimeArgs checks time-argument conflicts and syntax before opening the database.
func validateTimeArgs(cmd *cobra.Command, nowFn func() time.Time, t timeOptions, whenArg string) error {
	_, _, err := resolveTimeArgs(cmd, nowFn, nil, t, whenArg)
	return err
}

func resolveTimeArgs(cmd *cobra.Command, nowFn func() time.Time, store *storage.Store, t timeOptions, whenArg string) (report.Period, *int64, error) {
	hasWhen := strings.TrimSpace(whenArg) != ""
	hasRange := t.from != "" || t.to != ""
	hasBoot := cmd.Flags().Changed("boot")
	hasDays := cmd.Flags().Changed("days")
	hasMonth := t.month != ""
	hasLast := t.last != ""
	hasPeriod := t.period != ""

	if hasWhen && (hasRange || hasBoot || hasDays || hasMonth || hasLast || hasPeriod) {
		return report.Period{}, nil, usageErr(fmt.Errorf("cannot combine positional time %q with --from, --to, --boot, --last, --period, --days, or --month", whenArg))
	}

	activeFlags := 0
	for _, active := range []bool{hasRange, hasBoot, hasDays, hasMonth, hasLast, hasPeriod} {
		if active {
			activeFlags++
		}
	}
	if activeFlags > 1 {
		return report.Period{}, nil, usageErr(fmt.Errorf("specify only one of --from/--to, --boot, --last, --period, --days, or --month"))
	}
	if t.to != "" && t.from == "" {
		return report.Period{}, nil, usageErr(fmt.Errorf("--to requires --from"))
	}

	now := nowFn()
	bootTime := currentBootTime(now)

	if hasWhen {
		p, isBoot, err := report.ResolveTimeSpec(whenArg, now, bootTime)
		if err != nil {
			return report.Period{}, nil, usageErr(err)
		}
		if isBoot && store != nil {
			sid, bootPeriod, err := resolveSessionByOffset(cmd, now, store, "0")
			if err != nil {
				return report.Period{}, nil, err
			}
			return bootPeriod, sid, nil
		}
		return p, nil, nil
	}

	if hasBoot {
		if store != nil {
			sid, bootPeriod, err := resolveSessionByOffset(cmd, now, store, t.boot)
			if err != nil {
				return report.Period{}, nil, err
			}
			return bootPeriod, sid, nil
		}
		p, err := report.NamedPeriod(now, "boot", bootTime)
		if err != nil {
			return report.Period{}, nil, usageErr(err)
		}
		return p, nil, nil
	}

	if hasRange {
		p, err := report.FlexibleRangePeriod(t.from, t.to, now, bootTime)
		if err != nil {
			return report.Period{}, nil, usageErr(err)
		}
		lowerFrom := strings.ToLower(strings.TrimSpace(t.from))
		if (lowerFrom == "boot" || lowerFrom == "session") && t.to == "" && store != nil {
			sid, bootPeriod, err := resolveSessionByOffset(cmd, now, store, "0")
			if err == nil {
				return bootPeriod, sid, nil
			}
		}
		return p, nil, nil
	}

	if hasDays {
		p, err := report.DaysPeriod(now, t.days)
		if err != nil {
			return report.Period{}, nil, usageErr(err)
		}
		return p, nil, nil
	}
	if hasMonth {
		p, err := report.MonthPeriod(t.month, now.Location())
		if err != nil {
			return report.Period{}, nil, usageErr(err)
		}
		return p, nil, nil
	}
	if hasLast {
		p, err := report.LastPeriod(now, t.last)
		if err != nil {
			return report.Period{}, nil, usageErr(err)
		}
		return p, nil, nil
	}
	if hasPeriod {
		p, err := report.NamedPeriod(now, t.period, bootTime)
		if err != nil {
			return report.Period{}, nil, usageErr(err)
		}
		return p, nil, nil
	}

	return report.TodayPeriod(now), nil, nil
}

func resolveSessionByOffset(cmd *cobra.Command, now time.Time, store *storage.Store, offsetStr string) (*int64, report.Period, error) {
	offset, err := parseBootOffset(offsetStr)
	if err != nil {
		return nil, report.Period{}, err
	}
	bs, err := store.ResolveBootSessionByOffset(cmd.Context(), offset)
	if err != nil {
		if offset == 0 {
			bt := currentBootTime(now)
			if !bt.IsZero() {
				return nil, report.Period{From: bt, To: now}, nil
			}
		}
		return nil, report.Period{}, err
	}
	start := time.Unix(bs.StartedAt, 0).In(now.Location())
	end := time.Unix(bs.EndedAt, 0).In(now.Location())
	if offset == 0 && now.After(end) {
		end = now
	}
	sid := bs.ID
	return &sid, report.Period{From: start, To: end}, nil
}

func completeFixedValues(vals ...string) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return vals, cobra.ShellCompDirectiveNoFileComp
	}
}

func completeTimeSpecs(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return []string{"today", "yesterday", "7d", "30d", "week", "month", "year", "boot"}, cobra.ShellCompDirectiveNoFileComp
}

func completeInterfaces(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	names := make([]string, 0, len(ifaces))
	for _, ifc := range ifaces {
		if strings.HasPrefix(ifc.Name, toComplete) {
			names = append(names, ifc.Name)
		}
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}
