package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/husam/netlog/internal/config"
	"github.com/husam/netlog/internal/ipc"
	"github.com/husam/netlog/internal/report"
	"github.com/husam/netlog/internal/storage"
	"github.com/spf13/cobra"
)

type doctorCheck struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Details string `json:"details"`
	Hint    string `json:"hint,omitempty"`
}

type doctorReport struct {
	Checks   []doctorCheck `json:"checks"`
	Failures int           `json:"failures"`
	Warnings int           `json:"warnings"`
}

func newDoctorCmd(out io.Writer, opts *rootOptions) *cobra.Command {
	var sockPath string

	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose kernel BTF, netlogd socket, group membership, and database health",
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := resolveFormat(cmd, opts)
			if err != nil {
				return err
			}
			if format == "csv" {
				return usageErr(fmt.Errorf("--format csv is not supported for doctor"))
			}

			dbPath := opts.DBPath
			if dbPath == "" {
				cfgPath, explicit := resolveConfigPath(cmd, opts)
				cfg, err := config.LoadOrDefault(cfgPath, explicit)
				if err != nil {
					return usageErr(err)
				}
				dbPath = cfg.Storage.DBPath
			}

			rep := runDoctorChecks(cmd.Context(), sockPath, dbPath)
			if format == "json" {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(rep)
			}

			for _, c := range rep.Checks {
				fmt.Fprintf(out, "[%s] %-16s %s\n", c.Status, c.Name, c.Details)
				if c.Hint != "" {
					fmt.Fprintf(out, "       hint: %s\n", c.Hint)
				}
			}
			fmt.Fprintf(out, "\nSummary: %d failures, %d warnings\n", rep.Failures, rep.Warnings)
			if rep.Failures > 0 {
				return fmt.Errorf("doctor found %d failing check(s)", rep.Failures)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&sockPath, "socket", ipc.DefaultSocketPath, "path to netlogd Unix domain socket")
	return cmd
}

func runDoctorChecks(ctx context.Context, sockPath, dbPath string) doctorReport {
	var checks []doctorCheck

	if _, err := os.Stat("/sys/kernel/btf/vmlinux"); err == nil {
		checks = append(checks, doctorCheck{
			Name:    "kernel_btf",
			Status:  "PASS",
			Details: "/sys/kernel/btf/vmlinux is present",
		})
	} else {
		checks = append(checks, doctorCheck{
			Name:    "kernel_btf",
			Status:  "FAIL",
			Details: fmt.Sprintf("/sys/kernel/btf/vmlinux missing: %v", err),
			Hint:    "Ensure your kernel is built with CONFIG_DEBUG_INFO_BTF=y",
		})
	}

	if os.Geteuid() == 0 || isInGroup("netlog") {
		checks = append(checks, doctorCheck{
			Name:    "netlog_group",
			Status:  "PASS",
			Details: "current user has root or 'netlog' group access",
		})
	} else {
		checks = append(checks, doctorCheck{
			Name:    "netlog_group",
			Status:  "WARN",
			Details: "current user is not in the 'netlog' group",
			Hint:    "Run: sudo usermod -aG netlog $USER (then re-login)",
		})
	}

	sctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	st, sockErr := ipc.FetchStatus(sctx, sockPath)
	if sockErr != nil {
		checks = append(checks, doctorCheck{
			Name:    "daemon_socket",
			Status:  "WARN",
			Details: fmt.Sprintf("cannot reach %s: %v", sockPath, sockErr),
			Hint:    "Check service status with: systemctl status netlogd",
		})
	} else {
		checks = append(checks, doctorCheck{
			Name:    "daemon_socket",
			Status:  "PASS",
			Details: fmt.Sprintf("connected to %s (pid=%d, uptime=%ds)", sockPath, st.PID, st.UptimeSec),
		})
		if st.MapFullDrops > 0 {
			checks = append(checks, doctorCheck{
				Name:    "map_full_drops",
				Status:  "WARN",
				Details: fmt.Sprintf("%d eBPF map drops recorded", st.MapFullDrops),
				Hint:    "Consider lowering storage.flush_interval_sec or increasing BPF map size",
			})
		} else {
			checks = append(checks, doctorCheck{
				Name:    "map_full_drops",
				Status:  "PASS",
				Details: "0 eBPF map drops recorded",
			})
		}
	}

	if _, err := os.Stat(dbPath); errors.Is(err, os.ErrNotExist) {
		checks = append(checks, doctorCheck{
			Name:    "database",
			Status:  "WARN",
			Details: fmt.Sprintf("%s does not exist yet", dbPath),
			Hint:    "Start netlogd to initialize the database",
		})
	} else if err != nil {
		checks = append(checks, doctorCheck{
			Name:    "database",
			Status:  "FAIL",
			Details: fmt.Sprintf("cannot stat %s: %v", dbPath, err),
		})
	} else if store, err := storage.OpenReadOnly(dbPath); err != nil {
		checks = append(checks, doctorCheck{
			Name:    "database",
			Status:  "FAIL",
			Details: fmt.Sprintf("cannot open %s read-only: %v", dbPath, err),
		})
	} else {
		_ = store.Close()
		dbSize := uint64(fileSizeOrZero(dbPath))
		walSize := uint64(fileSizeOrZero(dbPath + "-wal"))
		checks = append(checks, doctorCheck{
			Name:    "database",
			Status:  "PASS",
			Details: fmt.Sprintf("%s readable (db=%s, wal=%s)", dbPath, report.FormatBytes(dbSize, false), report.FormatBytes(walSize, false)),
		})
	}

	rep := doctorReport{Checks: checks}
	for _, c := range checks {
		switch c.Status {
		case "FAIL":
			rep.Failures++
		case "WARN":
			rep.Warnings++
		}
	}
	return rep
}
