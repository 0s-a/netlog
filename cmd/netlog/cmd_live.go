package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os/signal"
	"sort"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/husam/netlog/internal/ipc"
	"github.com/husam/netlog/internal/report"
	"github.com/spf13/cobra"
)

func newLiveCmd(out io.Writer, opts *rootOptions) *cobra.Command {
	var sockPath string
	var f filterOptions
	var interval time.Duration
	var stream bool

	cmd := &cobra.Command{
		Use:     "top",
		Aliases: []string{"live"},
		Short:   "Show live per-application network throughput from netlogd",
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := resolveFormat(cmd, opts)
			if err != nil {
				return err
			}
			if format == "csv" {
				return usageErr(fmt.Errorf("--format csv is not supported for top"))
			}
			if f.Scope != "wan" && f.Scope != "lan" && f.Scope != "all" {
				return usageErr(fmt.Errorf("invalid --scope %q: must be 'wan', 'lan', or 'all'", f.Scope))
			}
			if f.Proto != "all" && f.Proto != "tcp" && f.Proto != "udp" {
				return usageErr(fmt.Errorf("invalid --proto %q: must be 'tcp', 'udp', or 'all'", f.Proto))
			}
			if f.SortBy != "" && f.SortBy != "total" && f.SortBy != "rx" && f.SortBy != "tx" && f.SortBy != "name" {
				return usageErr(fmt.Errorf("invalid --sort %q: must be 'total', 'rx', 'tx', or 'name'", f.SortBy))
			}
			if interval < time.Second {
				return usageErr(fmt.Errorf("invalid --interval %s: must be at least 1s", interval))
			}

			effectiveStream := stream || !isTTY(out)

			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			state := newLiveSession(f.Iface, f.Scope, f.Limit, effectiveStream, opts.RawBytes, format == "json")
			state.proto = f.Proto
			state.sortBy = f.SortBy
			state.noHeader = opts.NoHeader

			if interval <= time.Second {
				if err := ipc.StreamLive(ctx, sockPath, func(tick ipc.LiveTick) error {
					return state.RenderTick(out, tick)
				}); err != nil {
					return daemonErr(err)
				}
				return nil
			}

			bucketSec := int64(interval / time.Second)
			var acc []ipc.LiveSample
			var tickCount int64
			if err := ipc.StreamLive(ctx, sockPath, func(tick ipc.LiveTick) error {
				acc = append(acc, tick.Samples...)
				tickCount++
				if tickCount < bucketSec {
					return nil
				}
				averaged := make([]ipc.LiveSample, len(acc))
				for i, s := range acc {
					averaged[i] = ipc.LiveSample{
						App:     s.App,
						Iface:   s.Iface,
						IsLAN:   s.IsLAN,
						Proto:   s.Proto,
						RXBytes: s.RXBytes / uint64(tickCount),
						TXBytes: s.TXBytes / uint64(tickCount),
					}
				}
				acc = acc[:0]
				tickCount = 0
				return state.RenderTick(out, ipc.LiveTick{
					Timestamp: tick.Timestamp,
					Samples:   averaged,
				})
			}); err != nil {
				return daemonErr(err)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&sockPath, "socket", ipc.DefaultSocketPath, "path to netlogd Unix domain socket")
	cmd.Flags().DurationVar(&interval, "interval", time.Second, "display refresh interval (e.g. 1s, 2s, 5s)")
	cmd.Flags().BoolVar(&stream, "stream", false, "append output lines instead of refreshing the terminal screen")
	addFilterFlags(cmd, &f, true)
	return cmd
}

type liveRow struct {
	app          string
	rxRate       uint64
	txRate       uint64
	totalRate    uint64
	sessionTotal uint64
}

type liveSession struct {
	iface        string
	scope        string
	proto        string
	sortBy       string
	limit        int
	stream       bool
	rawBytes     bool
	jsonOut      bool
	noHeader     bool
	sessionByApp map[string]uint64
	sessionRX    uint64
	sessionTX    uint64
}

func newLiveSession(iface, scope string, limit int, stream, rawBytes, jsonOut bool) *liveSession {
	return &liveSession{
		iface:        iface,
		scope:        scope,
		limit:        limit,
		stream:       stream,
		rawBytes:     rawBytes,
		jsonOut:      jsonOut,
		sessionByApp: make(map[string]uint64),
	}
}

func matchScope(scope string, isLAN bool) bool {
	switch scope {
	case "", "wan":
		return !isLAN
	case "lan":
		return isLAN
	case "all":
		return true
	default:
		return false
	}
}

func matchProto(filter, sampleProto string) bool {
	if filter == "" || filter == "all" {
		return true
	}
	return sampleProto == filter
}

func (s *liveSession) RenderTick(out io.Writer, tick ipc.LiveTick) error {
	if s.jsonOut {
		return json.NewEncoder(out).Encode(tick)
	}

	type agg struct {
		rx uint64
		tx uint64
	}
	byApp := make(map[string]agg, len(tick.Samples))
	var totalRX, totalTX uint64
	for _, sample := range tick.Samples {
		if s.iface != "" && sample.Iface != s.iface {
			continue
		}
		if !matchScope(s.scope, sample.IsLAN) {
			continue
		}
		if !matchProto(s.proto, sample.Proto) {
			continue
		}
		a := byApp[sample.App]
		a.rx += sample.RXBytes
		a.tx += sample.TXBytes
		byApp[sample.App] = a
		totalRX += sample.RXBytes
		totalTX += sample.TXBytes
		s.sessionByApp[sample.App] += sample.RXBytes + sample.TXBytes
		s.sessionRX += sample.RXBytes
		s.sessionTX += sample.TXBytes
	}

	rows := make([]liveRow, 0, len(s.sessionByApp))
	for app, sessTotal := range s.sessionByApp {
		a := byApp[app]
		rows = append(rows, liveRow{
			app:          app,
			rxRate:       a.rx,
			txRate:       a.tx,
			totalRate:    a.rx + a.tx,
			sessionTotal: sessTotal,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		switch s.sortBy {
		case "rx":
			if rows[i].rxRate != rows[j].rxRate {
				return rows[i].rxRate > rows[j].rxRate
			}
		case "tx":
			if rows[i].txRate != rows[j].txRate {
				return rows[i].txRate > rows[j].txRate
			}
		case "name":
			return rows[i].app < rows[j].app
		default:
			if rows[i].totalRate != rows[j].totalRate {
				return rows[i].totalRate > rows[j].totalRate
			}
		}
		if rows[i].sessionTotal != rows[j].sessionTotal {
			return rows[i].sessionTotal > rows[j].sessionTotal
		}
		return rows[i].app < rows[j].app
	})
	if s.limit > 0 && len(rows) > s.limit {
		rows = rows[:s.limit]
	}

	if !s.stream {
		fmt.Fprint(out, "\033[H\033[2J")
	}
	ifaceLabel := "all"
	if s.iface != "" {
		ifaceLabel = s.iface
	}
	fmt.Fprintf(out, "[%s] Live Traffic | iface=%s | apps=%d | session=%s (Ctrl+C to stop)\n",
		tick.Timestamp.Local().Format("15:04:05"),
		ifaceLabel,
		len(s.sessionByApp),
		report.FormatBytes(s.sessionRX+s.sessionTX, s.rawBytes),
	)

	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if !s.noHeader {
		fmt.Fprintln(tw, "APP\tRX/s\tTX/s\tTOTAL/s\tSESSION")
	}
	for _, r := range rows {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			r.app,
			formatRate(r.rxRate, s.rawBytes),
			formatRate(r.txRate, s.rawBytes),
			formatRate(r.totalRate, s.rawBytes),
			report.FormatBytes(r.sessionTotal, s.rawBytes),
		)
	}
	fmt.Fprintf(tw, "TOTAL\t%s\t%s\t%s\t%s\n",
		formatRate(totalRX, s.rawBytes),
		formatRate(totalTX, s.rawBytes),
		formatRate(totalRX+totalTX, s.rawBytes),
		report.FormatBytes(s.sessionRX+s.sessionTX, s.rawBytes),
	)
	return tw.Flush()
}

func formatRate(b uint64, raw bool) string {
	return report.FormatBytes(b, raw) + "/s"
}
