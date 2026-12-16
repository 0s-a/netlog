package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/husam/netlog/internal/config"
	"github.com/husam/netlog/internal/storage"
	"github.com/spf13/cobra"
)

var Version = "v1.0.0-dev"

type rootOptions struct {
	ConfigPath string
	DBPath     string
	JSONOut    bool
	CSVOut     bool
	RawBytes   bool
	Limit      int
}

func resolveFormat(opts *rootOptions) (string, error) {
	if opts.JSONOut && opts.CSVOut {
		return "", errors.New("--json and --csv cannot be used together")
	}
	if opts.JSONOut {
		return "json", nil
	}
	if opts.CSVOut {
		return "csv", nil
	}
	return "table", nil
}

func openDB(cmd *cobra.Command, opts *rootOptions) (*storage.Store, error) {
	if opts.DBPath != "" {
		return storage.OpenReadOnly(opts.DBPath)
	}
	explicit := cmd.Flags().Changed("config")
	cfg, err := config.LoadOrDefault(opts.ConfigPath, explicit)
	if err != nil {
		return nil, err
	}
	return storage.OpenReadOnly(cfg.Storage.DBPath)
}

func NewRootCmd(now func() time.Time, out io.Writer) *cobra.Command {
	opts := &rootOptions{}

	rootCmd := &cobra.Command{
		Use:   "netlog",
		Short: "Netlog network usage monitor and reporter",
	}

	rootCmd.PersistentFlags().StringVar(&opts.ConfigPath, "config", config.DefaultPath, "path to config file")
	rootCmd.PersistentFlags().StringVar(&opts.DBPath, "db", "", "path to SQLite database (overrides config)")
	rootCmd.PersistentFlags().BoolVar(&opts.JSONOut, "json", false, "output in JSON format")
	rootCmd.PersistentFlags().BoolVar(&opts.CSVOut, "csv", false, "output in CSV format")
	rootCmd.PersistentFlags().BoolVar(&opts.RawBytes, "bytes", false, "output raw byte counts instead of human-readable units")

	rootCmd.AddCommand(newTodayCmd(now, out, opts))
	rootCmd.AddCommand(newReportCmd(now, out, opts))
	rootCmd.AddCommand(newAppCmd(now, out, opts))
	rootCmd.AddCommand(newStatusCmd(out, opts))
	rootCmd.AddCommand(newLiveCmd(out, opts))
	rootCmd.AddCommand(newDoctorCmd(out, opts))
	rootCmd.AddCommand(newCompletionCmd(out))
	rootCmd.AddCommand(newVersionCmd(out))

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
		os.Exit(1)
	}
}
