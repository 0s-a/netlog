package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os/signal"
	"sort"
	"syscall"
	"text/tabwriter"

	"github.com/husam/netlog/internal/ipc"
	"github.com/husam/netlog/internal/report"
	"github.com/spf13/cobra"
)

func newLiveCmd(out io.Writer, opts *rootOptions) *cobra.Command {
	var sockPath string
	var iface string
	var limit int

	cmd := &cobra.Command{
		Use:   "live",
		Short: "Stream live per-application network throughput from netlogd",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			return ipc.StreamLive(ctx, sockPath, func(tick ipc.LiveTick) error {
				if opts.JSONOut {
					return json.NewEncoder(out).Encode(tick)
				}

				type agg struct {
					rx uint64
					tx uint64
				}
				byApp := make(map[string]agg, len(tick.Samples))
				var totalRX, totalTX uint64
				for _, s := range tick.Samples {
					if iface != "" && s.Iface != iface {
						continue
					}
					a := byApp[s.App]
					a.rx += s.RXBytes
					a.tx += s.TXBytes
					byApp[s.App] = a
					totalRX += s.RXBytes
					totalTX += s.TXBytes
				}

				rows := make([]report.AppUsage, 0, len(byApp))
				for app, a := range byApp {
					rows = append(rows, report.AppUsage{
						App:        app,
						RXBytes:    a.rx,
						TXBytes:    a.tx,
						TotalBytes: a.rx + a.tx,
					})
				}
				sort.Slice(rows, func(i, j int) bool {
					if rows[i].TotalBytes != rows[j].TotalBytes {
						return rows[i].TotalBytes > rows[j].TotalBytes
					}
					return rows[i].App < rows[j].App
				})
				if limit > 0 && len(rows) > limit {
					rows = rows[:limit]
				}

				fmt.Fprintf(out, "\033[H\033[2J[%s] Live Traffic (Ctrl+C to stop)\n",
					tick.Timestamp.Local().Format("15:04:05"))
				tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
				fmt.Fprintln(tw, "APP\tRX/s\tTX/s\tTOTAL/s")
				for _, r := range rows {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n",
						r.App,
						formatRate(r.RXBytes, opts.RawBytes),
						formatRate(r.TXBytes, opts.RawBytes),
						formatRate(r.TotalBytes, opts.RawBytes),
					)
				}
				fmt.Fprintf(tw, "TOTAL\t%s\t%s\t%s\n",
					formatRate(totalRX, opts.RawBytes),
					formatRate(totalTX, opts.RawBytes),
					formatRate(totalRX+totalTX, opts.RawBytes),
				)
				return tw.Flush()
			})
		},
	}

	cmd.Flags().StringVar(&sockPath, "socket", ipc.DefaultSocketPath, "path to netlogd Unix domain socket")
	cmd.Flags().StringVar(&iface, "iface", "", "filter by network interface name (e.g. wlan0, eth0)")
	cmd.Flags().IntVar(&limit, "limit", 0, "limit number of top apps shown")
	return cmd
}

func formatRate(b uint64, raw bool) string {
	if raw {
		return fmt.Sprintf("%d B/s", b)
	}
	const unit = 1024.0
	v := float64(b)
	switch {
	case v >= unit*unit*unit:
		return fmt.Sprintf("%.2f GB/s", v/(unit*unit*unit))
	case v >= unit*unit:
		return fmt.Sprintf("%.2f MB/s", v/(unit*unit))
	case v >= unit:
		return fmt.Sprintf("%.2f KB/s", v/unit)
	default:
		return fmt.Sprintf("%d B/s", b)
	}
}
