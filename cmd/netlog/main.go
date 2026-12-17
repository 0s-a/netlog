package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/husam/netlog/internal/config"
	"github.com/husam/netlog/internal/report"
	"github.com/husam/netlog/internal/storage"
	"github.com/spf13/cobra"
)

var Version = "v1.0.0-dev"

const (
	exitOK                = 0
	exitErr               = 1
	exitUsage             = 2
	exitDaemonUnavailable = 3
)

const (
	groupMain   = "main"
	groupSystem = "system"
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

func NewRootCmd(now func() time.Time, out io.Writer) *cobra.Command {
	opts := &rootOptions{}

	rootCmd := &cobra.Command{
		Use:                        "netlog",
		Short:                      "Lightweight per-app network bandwidth monitor (eBPF)",
		SuggestionsMinimumDistance: 2,
		SilenceErrors:              true,
		SilenceUsage:               true,
		Example: `  netlog t                      # Live interactive monitor
  netlog r 7d -c                # Last 7 days with chart
  netlog r month --by d         # Daily breakdown of this month
  netlog a firefox -b           # Firefox usage since boot
  netlog b -1                   # Previous boot session summary
  netlog b -l                   # List boot sessions`,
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
		&cobra.Group{ID: groupMain, Title: "MONITORING & REPORTS"},
		&cobra.Group{ID: groupSystem, Title: "SYSTEM"},
	)

	rootCmd.PersistentFlags().StringVarP(&opts.Format, "format", "f", "table", "output format: table, json, or csv")
	rootCmd.PersistentFlags().BoolVar(&opts.RawBytes, "bytes", false, "output raw byte counts instead of human-readable units")
	rootCmd.PersistentFlags().StringVarP(&opts.ConfigPath, "config", "C", config.DefaultPath, "path to config file")
	rootCmd.PersistentFlags().StringVar(&opts.DBPath, "db", "", "path to SQLite database (overrides config)")
	rootCmd.PersistentFlags().BoolVar(&opts.NoColor, "no-color", false, "disable colored output (also respects NO_COLOR)")
	rootCmd.PersistentFlags().BoolVar(&opts.NoHeader, "no-header", false, "omit header row in table and csv output")

	_ = rootCmd.RegisterFlagCompletionFunc("format", completeFixedValues("table", "json", "csv"))

	topCmd := newLiveCmd(out, opts)
	topCmd.GroupID = groupMain

	todayCmd := newTodayCmd(now, out, opts)
	todayCmd.GroupID = groupMain

	reportCmd := newReportCmd(now, out, opts)
	reportCmd.GroupID = groupMain

	appCmd := newAppCmd(now, out, opts)
	appCmd.GroupID = groupMain

	bootCmd := newBootCmd(now, out, opts)
	bootCmd.GroupID = groupMain

	statusCmd := newStatusCmd(out, opts)
	statusCmd.GroupID = groupSystem

	doctorCmd := newDoctorCmd(out, opts)
	doctorCmd.GroupID = groupSystem

	completionCmd := newCompletionCmd(out)
	versionCmd := newVersionCmd(out)

	rootCmd.AddCommand(
		topCmd,
		todayCmd,
		reportCmd,
		appCmd,
		bootCmd,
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
