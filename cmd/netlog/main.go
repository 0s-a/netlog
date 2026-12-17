package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/husam/netlog/internal/config"
	"github.com/husam/netlog/internal/report"
	"github.com/husam/netlog/internal/storage"
	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

var Version = "v1.0.0-dev"

const (
	exitOK                = 0
	exitErr               = 1
	exitUsage             = 2
	exitDaemonUnavailable = 3
)

const (
	groupMonitoring = "monitoring"
	groupReports    = "reports"
	groupSystem     = "system"
	groupUtilities  = "utilities"
)

type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

func usageErr(err error) error {
	if err == nil {
		return nil
	}
	return &exitError{code: exitUsage, err: err}
}

func daemonErr(err error) error {
	if err == nil {
		return nil
	}
	return &exitError{code: exitDaemonUnavailable, err: err}
}

func exitCodeFor(err error) int {
	if err == nil {
		return exitOK
	}
	var ee *exitError
	if errors.As(err, &ee) {
		return ee.code
	}
	msg := err.Error()
	if strings.HasPrefix(msg, "unknown command ") || strings.Contains(msg, "arg(s), received ") {
		return exitUsage
	}
	return exitErr
}

func formatCLIError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	var hints []string

	if os.IsPermission(err) || strings.Contains(strings.ToLower(msg), "permission denied") {
		hints = append(hints, "Permission denied. Run: sudo usermod -aG netlog $USER && newgrp netlog")
	}
	if exitCodeFor(err) == exitDaemonUnavailable || strings.Contains(msg, ".sock") {
		hints = append(hints, "Cannot connect to netlogd. Start it with: sudo systemctl enable --now netlogd")
	}

	if len(hints) == 0 {
		return "Error: " + msg
	}
	return fmt.Sprintf("Error: %s\nHint: %s", msg, strings.Join(hints, "\nHint: "))
}

type rootOptions struct {
	ConfigPath string
	DBPath     string
	Format     string
	RawBytes   bool
	NoColor    bool
	NoHeader   bool
}

type filterOptions struct {
	Iface  string
	Scope  string
	Proto  string
	Limit  int
	SortBy string
}

func isTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func resolveConfigPath(cmd *cobra.Command, opts *rootOptions) (path string, explicit bool) {
	if cmd.Flags().Changed("config") {
		return opts.ConfigPath, true
	}
	if envPath := strings.TrimSpace(os.Getenv("NETLOG_CONFIG")); envPath != "" {
		return envPath, true
	}
	return opts.ConfigPath, false
}

func resolveFormat(cmd *cobra.Command, opts *rootOptions) (string, error) {
	format := opts.Format
	if !cmd.Flags().Changed("format") {
		if envFmt := strings.TrimSpace(os.Getenv("NETLOG_FORMAT")); envFmt != "" {
			format = envFmt
		}
	}
	format = strings.ToLower(strings.TrimSpace(format))
	switch format {
	case "", "table":
		return "table", nil
	case "json", "csv":
		return format, nil
	default:
		return "", usageErr(fmt.Errorf("invalid --format %q: must be table, json, or csv", format))
	}
}

func resolveNoColor(out io.Writer, opts *rootOptions) bool {
	if opts.NoColor || os.Getenv("NO_COLOR") != "" {
		return true
	}
	return !isTTY(out)
}

func resolveFormatOptions(out io.Writer, opts *rootOptions, chart bool) report.FormatOptions {
	return report.FormatOptions{
		RawBytes: opts.RawBytes,
		Chart:    chart,
		NoHeader: opts.NoHeader,
		Color:    !resolveNoColor(out, opts),
	}
}

func resolveDBPath(cmd *cobra.Command, opts *rootOptions) (string, error) {
	if opts.DBPath != "" {
		return opts.DBPath, nil
	}
	cfgPath, explicit := resolveConfigPath(cmd, opts)
	cfg, err := config.LoadOrDefault(cfgPath, explicit)
	if err != nil {
		return "", usageErr(err)
	}
	return cfg.Storage.DBPath, nil
}

func openDB(cmd *cobra.Command, opts *rootOptions) (*storage.Store, error) {
	dbPath, err := resolveDBPath(cmd, opts)
	if err != nil {
		return nil, err
	}
	return storage.OpenReadOnly(dbPath)
}

type rangeOptions struct {
	days   int
	month  string
	from   string
	to     string
	last   string
	period string
	boot   string
}

func currentBootTime(now time.Time) time.Time {
	var si unix.Sysinfo_t
	if err := unix.Sysinfo(&si); err != nil {
		return time.Time{}
	}
	return storage.BootTimeFromUptime(now, int64(si.Uptime))
}

func registerRangeFlags(cmd *cobra.Command, r *rangeOptions, defaultDays int, withMonth bool) {
	cmd.Flags().IntVar(&r.days, "days", defaultDays, "report over the last N days")
	if withMonth {
		cmd.Flags().StringVar(&r.month, "month", "", "report over a specific month (YYYY-MM)")
	}
	cmd.Flags().StringVar(&r.from, "from", "", "start date/time (YYYY-MM-DD, YYYY-MM-DD HH:MM, RFC3339, today, yesterday)")
	cmd.Flags().StringVar(&r.to, "to", "", "end date/time (defaults to now if omitted with --from)")
	cmd.Flags().StringVar(&r.last, "last", "", "relative lookback duration (e.g. 24h, 7d, 2w, 1mo, 1y)")
	cmd.Flags().StringVar(&r.period, "period", "", "named period: today, yesterday, week, last-week, month, last-month, year, all, boot")
	bootFlag := cmd.Flags().VarPF(&stringFlagValue{target: &r.boot}, "boot", "B", "report traffic for a device boot session offset (0 = current, -1 = previous)")
	bootFlag.NoOptDefVal = "0"
	_ = cmd.RegisterFlagCompletionFunc("period", completeFixedValues("today", "yesterday", "week", "last-week", "month", "last-month", "year", "all", "boot"))
}

type stringFlagValue struct {
	target *string
}

func (s *stringFlagValue) String() string   { return *s.target }
func (s *stringFlagValue) Set(v string) error { *s.target = v; return nil }
func (s *stringFlagValue) Type() string     { return "offset" }

func resolveReportPeriod(cmd *cobra.Command, nowFn func() time.Time, r rangeOptions, defaultDays int) (report.Period, error) {
	hasDays := cmd.Flags().Changed("days")
	hasMonth := r.month != ""
	hasRange := r.from != "" || r.to != ""
	hasLast := r.last != ""
	hasNamed := r.period != ""
	hasBoot := cmd.Flags().Changed("boot")

	activeModes := 0
	for _, active := range []bool{hasDays, hasMonth, hasRange, hasLast, hasNamed, hasBoot} {
		if active {
			activeModes++
		}
	}
	if activeModes > 1 {
		return report.Period{}, usageErr(fmt.Errorf("specify only one of --days, --month, --last, --period, --boot, or --from/--to"))
	}
	if r.to != "" && r.from == "" {
		return report.Period{}, usageErr(fmt.Errorf("--to requires --from"))
	}

	now := nowFn()
	loc := now.Location()
	var (
		period report.Period
		err    error
	)
	switch {
	case activeModes == 0:
		period, err = report.DaysPeriod(now, defaultDays)
	case hasDays:
		period, err = report.DaysPeriod(now, r.days)
	case hasMonth:
		period, err = report.MonthPeriod(r.month, loc)
	case hasLast:
		period, err = report.LastPeriod(now, r.last)
	case hasBoot:
		period, err = report.NamedPeriod(now, "boot", currentBootTime(now))
	case hasNamed:
		period, err = report.NamedPeriod(now, r.period, currentBootTime(now))
	default:
		period, err = report.FlexibleRangePeriod(r.from, r.to, now)
	}
	if err != nil {
		return report.Period{}, usageErr(err)
	}
	return period, nil
}

func resolveSessionByOffset(cmd *cobra.Command, now time.Time, store *storage.Store, offsetStr string) (*int64, report.Period, error) {
	offset := 0
	if strings.TrimSpace(offsetStr) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(offsetStr))
		if err != nil || n > 0 {
			return nil, report.Period{}, usageErr(fmt.Errorf("invalid boot session offset %q: must be <= 0 (e.g. 0, -1, -2)", offsetStr))
		}
		offset = n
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

func addFilterFlags(cmd *cobra.Command, f *filterOptions, withLimitAndSort bool) {
	cmd.Flags().StringVarP(&f.Iface, "iface", "i", "", "filter by network interface name (e.g. wlan0, eth0)")
	cmd.Flags().StringVarP(&f.Scope, "scope", "s", "all", "traffic scope: all, wan, or lan")
	cmd.Flags().StringVarP(&f.Proto, "proto", "p", "all", "protocol filter: all, tcp, or udp")
	if withLimitAndSort {
		cmd.Flags().IntVarP(&f.Limit, "limit", "n", 0, "limit number of top apps shown")
		cmd.Flags().StringVarP(&f.SortBy, "sort", "S", "total", "sort order: total, rx, tx, or name")
		_ = cmd.RegisterFlagCompletionFunc("sort", completeFixedValues("total", "rx", "tx", "name"))
	}

	_ = cmd.RegisterFlagCompletionFunc("iface", completeInterfaces)
	_ = cmd.RegisterFlagCompletionFunc("scope", completeFixedValues("wan", "lan", "all"))
	_ = cmd.RegisterFlagCompletionFunc("proto", completeFixedValues("all", "tcp", "udp"))
}

func completeFixedValues(vals ...string) func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
	return func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return vals, cobra.ShellCompDirectiveNoFileComp
	}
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

func NewRootCmd(now func() time.Time, out io.Writer) *cobra.Command {
	opts := &rootOptions{}

	rootCmd := &cobra.Command{
		Use:                        "netlog",
		Short:                      "Lightweight per-app network bandwidth monitor (eBPF)",
		SuggestionsMinimumDistance: 2,
		SilenceErrors:              true,
		SilenceUsage:               true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runToday(cmd, now, out, opts, filterOptions{
				Scope:  "all",
				Proto:  "all",
				SortBy: "total",
			}, false)
		},
	}

	rootCmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return usageErr(err)
	})

	rootCmd.AddGroup(
		&cobra.Group{ID: groupMonitoring, Title: "MONITORING"},
		&cobra.Group{ID: groupReports, Title: "REPORTS"},
		&cobra.Group{ID: groupSystem, Title: "SYSTEM"},
		&cobra.Group{ID: groupUtilities, Title: "UTILITIES"},
	)

	rootCmd.PersistentFlags().StringVarP(&opts.Format, "format", "f", "table", "output format: table, json, or csv")
	rootCmd.PersistentFlags().BoolVarP(&opts.RawBytes, "bytes", "b", false, "output raw byte counts instead of human-readable units")
	rootCmd.PersistentFlags().StringVarP(&opts.ConfigPath, "config", "C", config.DefaultPath, "path to config file")
	rootCmd.PersistentFlags().StringVar(&opts.DBPath, "db", "", "path to SQLite database (overrides config)")
	rootCmd.PersistentFlags().BoolVar(&opts.NoColor, "no-color", false, "disable colored output (also respects NO_COLOR)")
	rootCmd.PersistentFlags().BoolVar(&opts.NoHeader, "no-header", false, "omit header row in table and csv output")

	_ = rootCmd.RegisterFlagCompletionFunc("format", completeFixedValues("table", "json", "csv"))

	topCmd := newLiveCmd(out, opts)
	topCmd.GroupID = groupMonitoring

	todayCmd := newTodayCmd(now, out, opts)
	todayCmd.GroupID = groupReports

	reportCmd := newReportCmd(now, out, opts)
	reportCmd.GroupID = groupReports

	appCmd := newAppCmd(now, out, opts)
	appCmd.GroupID = groupReports

	sessionsCmd := newSessionsCmd(now, out, opts)
	sessionsCmd.GroupID = groupReports

	statusCmd := newStatusCmd(out, opts)
	statusCmd.GroupID = groupSystem

	doctorCmd := newDoctorCmd(out, opts)
	doctorCmd.GroupID = groupSystem

	completionCmd := newCompletionCmd(out)
	completionCmd.GroupID = groupUtilities

	versionCmd := newVersionCmd(out)
	versionCmd.GroupID = groupUtilities

	rootCmd.AddCommand(
		topCmd,
		todayCmd,
		reportCmd,
		appCmd,
		sessionsCmd,
		statusCmd,
		doctorCmd,
		completionCmd,
		versionCmd,
		newManCmd(out),
	)

	return rootCmd
}

func newVersionCmd(out io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version number of netlog",
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := fmt.Fprintln(out, Version)
			return err
		},
	}
}

func main() {
	rootCmd := NewRootCmd(time.Now, os.Stdout)
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, formatCLIError(err))
		os.Exit(exitCodeFor(err))
	}
}
