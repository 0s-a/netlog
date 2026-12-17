package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/user"
	"strconv"
	"time"

	"github.com/husam/netlog/internal/ipc"
	"github.com/spf13/cobra"
)

type statusReport struct {
	Daemon       ipc.StatusResponse `json:"daemon"`
	SocketPath   string             `json:"socket_path"`
	SocketErr    string             `json:"socket_error,omitempty"`
	BTFAvailable bool               `json:"btf_available"`
	DBPath       string             `json:"db_path"`
	DBSizeBytes  int64              `json:"db_size_bytes"`
	WALSizeBytes int64              `json:"wal_size_bytes"`
	InNetlogGrp  bool               `json:"in_netlog_group"`
}

func newStatusCmd(out io.Writer, opts *rootOptions) *cobra.Command {
	var sockPath string

	cmd := &cobra.Command{
		Use:     "status",
		Aliases: []string{"st"},
		Short:   "Show netlogd status, kernel BTF support, database size, and drop counters",
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := resolveFormat(cmd, opts)
			if err != nil {
				return err
			}
			if format == "csv" {
				return usageErr(fmt.Errorf("--format csv is not supported for status"))
			}

			dbPath, err := resolveDBPath(cmd, opts)
			if err != nil {
				return err
			}

			_, btfErr := os.Stat("/sys/kernel/btf/vmlinux")
			rep := statusReport{
				SocketPath:   sockPath,
				BTFAvailable: btfErr == nil,
				DBPath:       dbPath,
				DBSizeBytes:  fileSizeOrZero(dbPath),
				WALSizeBytes: fileSizeOrZero(dbPath + "-wal"),
				InNetlogGrp:  isInGroup("netlog"),
			}

			ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Second)
			defer cancel()
			st, err := ipc.FetchStatus(ctx, sockPath)
			if err != nil {
				rep.SocketErr = err.Error()
			} else {
				rep.Daemon = st
			}

			if format == "json" {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				if err := enc.Encode(rep); err != nil {
					return err
				}
				if !rep.Daemon.Running {
					return daemonErr(fmt.Errorf("netlogd is unreachable (%s)", rep.SocketErr))
				}
				return nil
			}

			useColor := !resolveNoColor(out, opts)
			c := func(code, s string) string {
				if !useColor {
					return s
				}
				return code + s + "\033[0m"
			}

			fmt.Fprintf(out, "Daemon:         ")
			if rep.Daemon.Running {
				fmt.Fprintf(out, "%s\n", c("\033[32m", fmt.Sprintf("running (pid=%d, uptime=%ds, live_clients=%d)",
					rep.Daemon.PID, rep.Daemon.UptimeSec, rep.Daemon.LiveClients)))
			} else {
				fmt.Fprintf(out, "%s\n", c("\033[31m", fmt.Sprintf("unreachable (%s)", rep.SocketErr)))
			}
			if rep.Daemon.LastFlushAt != nil {
				fmt.Fprintf(out, "Last Flush:     %s\n", rep.Daemon.LastFlushAt.Local().Format(time.RFC3339))
			} else {
				fmt.Fprintf(out, "Last Flush:     %s\n", c("\033[90m", "none"))
			}
			dropsStr := fmt.Sprintf("%d", rep.Daemon.MapFullDrops)
			if rep.Daemon.MapFullDrops > 0 {
				dropsStr = c("\033[33m", dropsStr)
			} else {
				dropsStr = c("\033[32m", dropsStr)
			}
			fmt.Fprintf(out, "Map Full Drops: %s\n", dropsStr)
			btfStr := fmt.Sprintf("%v", rep.BTFAvailable)
			if rep.BTFAvailable {
				btfStr = c("\033[32m", btfStr)
			} else {
				btfStr = c("\033[31m", btfStr)
			}
			fmt.Fprintf(out, "Kernel BTF:     %s\n", btfStr)
			fmt.Fprintf(out, "Database:       %s (%d bytes, WAL %d bytes)\n",
				rep.DBPath, rep.DBSizeBytes, rep.WALSizeBytes)
			grpStr := fmt.Sprintf("%v", rep.InNetlogGrp)
			if rep.InNetlogGrp {
				grpStr = c("\033[32m", grpStr)
			} else {
				grpStr = c("\033[33m", grpStr)
			}
			fmt.Fprintf(out, "Group 'netlog': %s\n", grpStr)
			if !rep.Daemon.Running {
				return daemonErr(fmt.Errorf("netlogd is unreachable (%s)", rep.SocketErr))
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&sockPath, "socket", ipc.DefaultSocketPath, "path to netlogd Unix domain socket")
	return cmd
}

func fileSizeOrZero(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func isInGroup(name string) bool {
	if os.Geteuid() == 0 {
		return true
	}
	grp, err := user.LookupGroup(name)
	if err != nil {
		return false
	}
	gid, err := strconv.Atoi(grp.Gid)
	if err != nil {
		return false
	}
	gids, err := os.Getgroups()
	if err != nil {
		return false
	}
	for _, g := range gids {
		if g == gid {
			return true
		}
	}
	return false
}
