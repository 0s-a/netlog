package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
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
	var bootMode bool

	cmd := &cobra.Command{
		Use:     "top",
		Aliases: []string{"t", "live"},
		Short:   "Interactive live per-application network bandwidth monitor",
		Example: `  netlog t                      # Live interactive monitor
  netlog t -b -i wlan0          # Live monitor with boot totals on wlan0
  netlog t -r 2s -p tcp         # Refresh every 2s, TCP only`,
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

			tty := isTTY(out)
			stdinTTY := isTTY(os.Stdin)
			effectiveStream := stream || !tty
			useColor := !resolveNoColor(out, opts) && !effectiveStream && format != "json"

			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()

			if !effectiveStream && format != "json" && tty {
				_, _ = io.WriteString(out, "\033[?1049h\033[?25l")
				defer func() {
					_, _ = io.WriteString(out, "\033[?25h\033[?1049l")
				}()
			}

			state := newLiveSession(f.Iface, f.Scope, f.Limit, effectiveStream, opts.RawBytes, format == "json")
			state.proto = f.Proto
			state.sortBy = f.SortBy
			state.noHeader = opts.NoHeader
			state.useColor = useColor
			state.interval = interval
			state.bootMode = bootMode
			loadBootBaselineForLive(cmd, opts, f, state)

			if !effectiveStream && format != "json" && tty {
				winchCh := make(chan os.Signal, 1)
				signal.Notify(winchCh, syscall.SIGWINCH)
				defer signal.Stop(winchCh)
				go func() {
					for {
						select {
						case <-ctx.Done():
							return
						case <-winchCh:
							state.Redraw(out)
						}
					}
				}()
			}

			if !effectiveStream && format != "json" && tty && stdinTTY {
				stdinFD := int(os.Stdin.Fd())
				if restore, err := enableRawMode(stdinFD); err == nil {
					defer restore()
					state.interactive = true
					go readKeysLoopFD(ctx, stdinFD, func(b byte) {
						if state.HandleKey(b, out) {
							stop()
						}
					})
				}
			}

			runStream := func() error {
				if interval <= time.Second {
					return ipc.StreamLive(ctx, sockPath, func(tick ipc.LiveTick) error {
						return state.RenderTick(out, tick)
					})
				}

				bucketSec := int64(interval / time.Second)
				type aggKey struct {
					app   string
					iface string
					isLAN bool
					proto string
				}
				acc := make(map[aggKey]ipc.LiveSample)
				var tickCount int64
				return ipc.StreamLive(ctx, sockPath, func(tick ipc.LiveTick) error {
					for _, s := range tick.Samples {
						k := aggKey{app: s.App, iface: s.Iface, isLAN: s.IsLAN, proto: s.Proto}
						cur := acc[k]
						cur.App = s.App
						cur.Iface = s.Iface
						cur.IsLAN = s.IsLAN
						cur.Proto = s.Proto
						cur.RXBytes += s.RXBytes
						cur.TXBytes += s.TXBytes
						acc[k] = cur
					}
					tickCount++
					if tickCount < bucketSec {
						return nil
					}
					merged := make([]ipc.LiveSample, 0, len(acc))
					for _, s := range acc {
						merged = append(merged, s)
					}
					clear(acc)
					tickCount = 0
					return state.RenderTick(out, ipc.LiveTick{
						Timestamp: tick.Timestamp,
						Samples:   merged,
					})
				})
			}

			if err := runStream(); err != nil && !errors.Is(err, context.Canceled) {
				return daemonErr(err)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&sockPath, "socket", ipc.DefaultSocketPath, "path to netlogd Unix domain socket")
	cmd.Flags().DurationVarP(&interval, "interval", "r", time.Second, "display refresh interval (e.g. 1s, 2s, 5s)")
	cmd.Flags().BoolVar(&stream, "stream", false, "append output lines instead of refreshing the terminal screen")
	cmd.Flags().BoolVarP(&bootMode, "boot", "b", false, "show cumulative boot session totals instead of live-only session")
	registerFilterFlags(cmd, &f, true)
	return cmd
}

func loadBootBaselineForLive(cmd *cobra.Command, opts *rootOptions, f filterOptions, state *liveSession) {
	store, err := openDB(cmd, opts)
	if err != nil {
		return
	}
	defer store.Close()

	sid, period, err := resolveSessionByOffset(cmd, time.Now(), store, "0")
	if err != nil {
		return
	}
	summary, err := report.QuerySummaryWithOptions(cmd.Context(), store.DB(), period, report.QueryOptions{
		Iface:     f.Iface,
		Scope:     f.Scope,
		Proto:     f.Proto,
		SessionID: sid,
	})
	if err != nil {
		return
	}
	byApp := make(map[string]sessionAppTotals, len(summary.Apps))
	for _, a := range summary.Apps {
		byApp[a.App] = sessionAppTotals{rx: a.RXBytes, tx: a.TXBytes}
	}
	state.SetBootBaseline(byApp, summary.Total.RXBytes, summary.Total.TXBytes)
}
