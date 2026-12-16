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
	var scope string
	var proto string
	var limit int
	var stream bool

	cmd := &cobra.Command{
		Use:     "live",
		Aliases: []string{"top"},
		Short:   "Show live per-application network throughput from netlogd",
		RunE: func(cmd *cobra.Command, args []string) error {
			if scope != "wan" && scope != "lan" && scope != "all" {
				return fmt.Errorf("invalid --scope %q: must be 'wan', 'lan', or 'all'", scope)
			}
			if proto != "all" && proto != "tcp" && proto != "udp" {
				return fmt.Errorf("invalid --proto %q: must be 'tcp', 'udp', or 'all'", proto)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			state := newLiveSession(iface, scope, limit, stream, opts.RawBytes, opts.JSONOut)
			state.proto = proto
			return ipc.StreamLive(ctx, sockPath, func(tick ipc.LiveTick) error {
				return state.RenderTick(out, tick)
			})
		},
	}

	cmd.Flags().StringVar(&sockPath, "socket", ipc.DefaultSocketPath, "path to netlogd Unix domain socket")
	cmd.Flags().StringVar(&iface, "iface", "", "filter by network interface name (e.g. wlan0, eth0)")
	cmd.Flags().StringVar(&scope, "scope", "wan", "traffic scope: wan, lan, or all")
	cmd.Flags().StringVar(&proto, "proto", "all", "protocol filter: tcp, udp, or all")
	cmd.Flags().IntVar(&limit, "limit", 0, "limit number of top apps shown")
	cmd.Flags().BoolVar(&stream, "stream", false, "append output lines instead of refreshing the terminal screen")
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
	limit        int
	stream       bool
	rawBytes     bool
	jsonOut      bool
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
		if rows[i].totalRate != rows[j].totalRate {
			return rows[i].totalRate > rows[j].totalRate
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
	fmt.Fprintln(tw, "APP\tRX/s\tTX/s\tTOTAL/s\tSESSION")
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
