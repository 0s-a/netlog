package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"syscall"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/husam/netlog/internal/ipc"
	"github.com/husam/netlog/internal/report"
	"github.com/spf13/cobra"
	"golang.org/x/sys/unix"
)

const (
	defaultTermCols = 100
	defaultTermRows = 30
	sparklineWidth  = 24
	activityWidth   = 8
)

var sparkBlocks = []rune("▁▂▃▄▅▆▇█")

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
				var acc []ipc.LiveSample
				var tickCount int64
				return ipc.StreamLive(ctx, sockPath, func(tick ipc.LiveTick) error {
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
				})
			}

			if err := runStream(); err != nil && !errors.Is(err, context.Canceled) {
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

type sessionAppTotals struct {
	rx uint64
	tx uint64
}

type liveRow struct {
	app       string
	rxRate    uint64
	txRate    uint64
	totalRate uint64
	sessionRX uint64
	sessionTX uint64
}

type liveSession struct {
	mu           sync.Mutex
	iface        string
	scope        string
	proto        string
	sortBy       string
	limit        int
	stream       bool
	rawBytes     bool
	jsonOut      bool
	noHeader     bool
	useColor     bool
	interactive  bool
	paused       bool
	interval     time.Duration
	sessionByApp map[string]sessionAppTotals
	sessionRX    uint64
	sessionTX    uint64
	peakTotal    uint64
	rxHistory    []uint64
	txHistory    []uint64
	lastTick     *ipc.LiveTick
	termSizeFn   func() (int, int)
}

func newLiveSession(iface, scope string, limit int, stream, rawBytes, jsonOut bool) *liveSession {
	return &liveSession{
		iface:        iface,
		scope:        scope,
		proto:        "all",
		sortBy:       "total",
		limit:        limit,
		stream:       stream,
		rawBytes:     rawBytes,
		jsonOut:      jsonOut,
		interval:     time.Second,
		sessionByApp: make(map[string]sessionAppTotals),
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

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.paused {
		return nil
	}

	tickCopy := tick
	s.lastTick = &tickCopy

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
		st := s.sessionByApp[sample.App]
		st.rx += sample.RXBytes
		st.tx += sample.TXBytes
		s.sessionByApp[sample.App] = st
		s.sessionRX += sample.RXBytes
		s.sessionTX += sample.TXBytes
	}

	rows, totalRX, totalTX := s.computeRowsLocked(tick)
	totalRate := totalRX + totalTX
	if totalRate > s.peakTotal {
		s.peakTotal = totalRate
	}
	s.rxHistory = appendHistory(s.rxHistory, totalRX, sparklineWidth)
	s.txHistory = appendHistory(s.txHistory, totalTX, sparklineWidth)

	if s.stream {
		return s.renderStream(out, tick, rows, totalRX, totalTX)
	}

	cols, termRows := s.getTermSize(out)
	frame := s.buildTUIFrame(tick, rows, totalRX, totalTX, cols, termRows)
	_, err := out.Write(frame)
	return err
}

func (s *liveSession) computeRowsLocked(tick ipc.LiveTick) ([]liveRow, uint64, uint64) {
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
	}

	rows := make([]liveRow, 0, len(s.sessionByApp))
	for app, st := range s.sessionByApp {
		a := byApp[app]
		rows = append(rows, liveRow{
			app:       app,
			rxRate:    a.rx,
			txRate:    a.tx,
			totalRate: a.rx + a.tx,
			sessionRX: st.rx,
			sessionTX: st.tx,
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
		si := rows[i].sessionRX + rows[i].sessionTX
		sj := rows[j].sessionRX + rows[j].sessionTX
		if si != sj {
			return si > sj
		}
		return rows[i].app < rows[j].app
	})
	if s.limit > 0 && len(rows) > s.limit {
		rows = rows[:s.limit]
	}
	return rows, totalRX, totalTX
}

// HandleKey processes a single raw-mode keypress and returns true if the session should quit.
func (s *liveSession) HandleKey(b byte, out io.Writer) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	changed := false
	switch b {
	case 'q', 'Q', 0x1b, 0x03:
		return true
	case 's', 'S':
		s.sortBy = cycleOption(s.sortBy, []string{"total", "rx", "tx", "name"})
		changed = true
	case 'p', 'P':
		s.proto = cycleOption(s.proto, []string{"all", "tcp", "udp"})
		changed = true
	case 'w', 'W':
		s.scope = cycleOption(s.scope, []string{"wan", "lan", "all"})
		changed = true
	case ' ':
		s.paused = !s.paused
		changed = true
	case 'r', 'R':
		s.sessionByApp = make(map[string]sessionAppTotals)
		s.sessionRX = 0
		s.sessionTX = 0
		s.peakTotal = 0
		s.rxHistory = nil
		s.txHistory = nil
		changed = true
	}

	if changed && s.lastTick != nil && !s.stream && !s.jsonOut {
		rows, totalRX, totalTX := s.computeRowsLocked(*s.lastTick)
		cols, termRows := s.getTermSize(out)
		frame := s.buildTUIFrame(*s.lastTick, rows, totalRX, totalTX, cols, termRows)
		_, _ = out.Write(frame)
	}
	return false
}

func cycleOption(cur string, order []string) string {
	for i, v := range order {
		if v == cur {
			return order[(i+1)%len(order)]
		}
	}
	return order[0]
}

func enableRawMode(fd int) (func(), error) {
	orig, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return nil, err
	}
	raw := *orig
	raw.Lflag &^= unix.ECHO | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Iflag &^= unix.IXON | unix.ICRNL
	raw.Cc[unix.VMIN] = 1
	raw.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &raw); err != nil {
		return nil, err
	}
	return func() {
		_ = unix.IoctlSetTermios(fd, unix.TCSETS, orig)
	}, nil
}

func readKeysLoopFD(ctx context.Context, fd int, onKey func(byte)) {
	var buf [1]byte
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for {
		if ctx.Err() != nil {
			return
		}
		n, err := unix.Poll(fds, 100)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return
		}
		if n == 0 {
			continue
		}
		if fds[0].Revents&(unix.POLLERR|unix.POLLNVAL) != 0 {
			return
		}
		if fds[0].Revents&unix.POLLIN != 0 {
			nr, rerr := unix.Read(fd, buf[:])
			if nr > 0 {
				onKey(buf[0])
				continue
			}
			if rerr != nil && (errors.Is(rerr, unix.EINTR) || errors.Is(rerr, unix.EAGAIN)) {
				continue
			}
			return
		}
		if fds[0].Revents&unix.POLLHUP != 0 {
			return
		}
	}
}

func (s *liveSession) renderStream(out io.Writer, tick ipc.LiveTick, rows []liveRow, totalRX, totalTX uint64) error {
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
			report.FormatBytes(r.sessionRX+r.sessionTX, s.rawBytes),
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

func (s *liveSession) getTermSize(out io.Writer) (int, int) {
	if s.termSizeFn != nil {
		return s.termSizeFn()
	}
	if f, ok := out.(*os.File); ok {
		if ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ); err == nil && ws.Col > 0 && ws.Row > 0 {
			return int(ws.Col), int(ws.Row)
		}
	}
	return defaultTermCols, defaultTermRows
}

type ansiPalette struct {
	enabled bool
}

func (p ansiPalette) wrap(code, s string) string {
	if !p.enabled || s == "" {
		return s
	}
	return code + s + "\033[0m"
}

func (p ansiPalette) frame(s string) string { return p.wrap("\033[90m", s) }
func (p ansiPalette) title(s string) string { return p.wrap("\033[1;37m", s) }
func (p ansiPalette) dim(s string) string   { return p.wrap("\033[2;90m", s) }

func (p ansiPalette) rx(s string, bytesPerSec uint64) string {
	if bytesPerSec >= 1024*1024 {
		return p.wrap("\033[1;36m", s)
	}
	return p.wrap("\033[36m", s)
}

func (p ansiPalette) tx(s string, bytesPerSec uint64) string {
	if bytesPerSec >= 1024*1024 {
		return p.wrap("\033[1;32m", s)
	}
	return p.wrap("\033[32m", s)
}

func (p ansiPalette) activity(ratio float64, bar string) string {
	if !p.enabled {
		return bar
	}
	switch {
	case ratio > 0.70:
		return p.wrap("\033[31m", bar)
	case ratio >= 0.30:
		return p.wrap("\033[33m", bar)
	default:
		return p.wrap("\033[32m", bar)
	}
}

func (s *liveSession) buildTUIFrame(tick ipc.LiveTick, rows []liveRow, totalRX, totalTX uint64, cols, termRows int) []byte {
	if cols < 20 {
		cols = 20
	}
	if termRows < 10 {
		termRows = 10
	}

	p := ansiPalette{enabled: s.useColor}
	ifaceLabel := "all"
	if s.iface != "" {
		ifaceLabel = s.iface
	}
	scopeLabel := s.scope
	if scopeLabel == "" {
		scopeLabel = "wan"
	}
	protoLabel := s.proto
	if protoLabel == "" {
		protoLabel = "all"
	}
	sortLabel := s.sortBy
	if sortLabel == "" {
		sortLabel = "total"
	}
	intervalLabel := s.interval.String()
	if s.interval == 0 {
		intervalLabel = "1s"
	}

	var lines []string

	// Top summary panel
	if cols >= 90 {
		leftInner := (cols * 58 / 100) - 2
		if leftInner < 30 {
			leftInner = 30
		}
		rightInner := cols - leftInner - 3
		if rightInner < 20 {
			rightInner = 20
		}

		leftTitle := " ⇅ netlog top "
		rightTitle := " SESSION & FILTERS "
		topBorder := p.frame("╭─") + p.title(leftTitle) +
			p.frame(repeatStr("─", leftInner-visibleLen(leftTitle)-1)) +
			p.frame("┬─") + p.title(rightTitle) +
			p.frame(repeatStr("─", rightInner-visibleLen(rightTitle)-1)) +
			p.frame("╮")
		lines = append(lines, topBorder)

		sparkLen := leftInner - 24
		if sparkLen > sparklineWidth {
			sparkLen = sparklineWidth
		}
		if sparkLen < 5 {
			sparkLen = 5
		}

		rxVal := padLeftVisible(formatRate(totalRX, s.rawBytes), 11)
		txVal := padLeftVisible(formatRate(totalTX, s.rawBytes), 11)
		totVal := padLeftVisible(formatRate(totalRX+totalTX, s.rawBytes), 11)
		peakVal := formatRate(s.peakTotal, s.rawBytes)

		rxSpark := renderSparkline(s.rxHistory, sparkLen)
		txSpark := renderSparkline(s.txHistory, sparkLen)

		l1 := "  " + p.rx("▼ RX:  "+rxVal, totalRX) + "  " + p.rx(rxSpark, totalRX)
		l2 := "  " + p.tx("▲ TX:  "+txVal, totalTX) + "  " + p.tx(txSpark, totalTX)
		l3 := "  " + p.title("Σ TOT: "+totVal) + "  " + p.dim("Peak: "+peakVal)

		r1 := fmt.Sprintf("  Interface : %s", ifaceLabel)
		r2 := fmt.Sprintf("  Scope     : %s  %s Proto: %s", scopeLabel, p.frame("│"), protoLabel)
		r3 := fmt.Sprintf("  Session   : %s  %s",
			p.rx("▼ "+report.FormatBytes(s.sessionRX, s.rawBytes), s.sessionRX),
			p.tx("▲ "+report.FormatBytes(s.sessionTX, s.rawBytes), s.sessionTX))

		lines = append(lines,
			p.frame("│")+fitVisible(l1, leftInner)+p.frame("│")+fitVisible(r1, rightInner)+p.frame("│"),
			p.frame("│")+fitVisible(l2, leftInner)+p.frame("│")+fitVisible(r2, rightInner)+p.frame("│"),
			p.frame("│")+fitVisible(l3, leftInner)+p.frame("│")+fitVisible(r3, rightInner)+p.frame("│"),
			p.frame("╰"+repeatStr("─", leftInner)+"┴"+repeatStr("─", rightInner)+"╯"),
		)
	} else {
		inner := cols - 2
		title := " ⇅ netlog top "
		lines = append(lines,
			p.frame("╭─")+p.title(title)+p.frame(repeatStr("─", inner-visibleLen(title)-1)+"╮"),
			p.frame("│")+fitVisible(fmt.Sprintf(" %s  %s  %s",
				p.rx("▼ "+formatRate(totalRX, s.rawBytes), totalRX),
				p.tx("▲ "+formatRate(totalTX, s.rawBytes), totalTX),
				p.title("Σ "+formatRate(totalRX+totalTX, s.rawBytes))), inner)+p.frame("│"),
			p.frame("│")+fitVisible(fmt.Sprintf(" %s │ %s/%s │ Sess: ▼%s ▲%s",
				ifaceLabel, scopeLabel, protoLabel,
				report.FormatBytes(s.sessionRX, s.rawBytes),
				report.FormatBytes(s.sessionTX, s.rawBytes)), inner)+p.frame("│"),
			p.frame("╰"+repeatStr("─", inner)+"╯"),
		)
	}

	// Middle panel: Active Applications
	innerW := cols - 2
	appsTitle := fmt.Sprintf(" ACTIVE APPLICATIONS (%d) ", len(rows))
	lines = append(lines, p.frame("╭─")+p.title(appsTitle)+p.frame(repeatStr("─", innerW-visibleLen(appsTitle)-1)+"╮"))

	showSessionCols := cols >= 95
	appColW := 18
	if cols < 70 {
		appColW = 12
	} else if showSessionCols && cols > 105 {
		appColW += cols - 105
		if appColW > 28 {
			appColW = 28
		}
	}

	if !s.noHeader {
		var hdr string
		if showSessionCols {
			hdr = fmt.Sprintf(" %s  %s  %s  %s  %s  %s  %s",
				padRightVisible("APP", appColW),
				padLeftVisible("RX/s", 11),
				padLeftVisible("TX/s", 11),
				padLeftVisible("TOTAL/s", 11),
				padRightVisible("ACTIVITY", activityWidth),
				padLeftVisible("SESSION RX", 10),
				padLeftVisible("SESSION TX", 10),
			)
		} else {
			hdr = fmt.Sprintf(" %s  %s  %s  %s  %s",
				padRightVisible("APP", appColW),
				padLeftVisible("RX/s", 11),
				padLeftVisible("TX/s", 11),
				padLeftVisible("TOTAL/s", 11),
				padRightVisible("ACTIVITY", activityWidth),
			)
		}
		lines = append(lines,
			p.frame("│")+p.title(fitVisible(hdr, innerW))+p.frame("│"),
			p.frame("│")+" "+p.frame(repeatStr("─", innerW-2))+" "+p.frame("│"),
		)
	}

	// Reserve lines for top panel + table header + bottom border + footer
	reserved := len(lines) + 2
	maxRows := termRows - reserved
	if maxRows < 1 {
		maxRows = 1
	}
	visibleRows := rows
	if len(visibleRows) > maxRows {
		visibleRows = visibleRows[:maxRows]
	}

	totalRateAll := totalRX + totalTX
	if len(visibleRows) == 0 {
		lines = append(lines, p.frame("│")+fitVisible(p.dim(" Waiting for traffic..."), innerW)+p.frame("│"))
	} else {
		for _, r := range visibleRows {
			ratio := 0.0
			if totalRateAll > 0 {
				ratio = float64(r.totalRate) / float64(totalRateAll)
			}
			bar := renderActivityBar(ratio, activityWidth)

			appStr := padRightVisible(truncateVisible(r.app, appColW), appColW)
			rxStr := padLeftVisible(formatRate(r.rxRate, s.rawBytes), 11)
			txStr := padLeftVisible(formatRate(r.txRate, s.rawBytes), 11)
			totStr := padLeftVisible(formatRate(r.totalRate, s.rawBytes), 11)

			var rowContent string
			if r.totalRate == 0 {
				if showSessionCols {
					rowContent = fmt.Sprintf(" %s  %s  %s  %s  %s  %s  %s",
						p.dim(appStr),
						p.dim(rxStr),
						p.dim(txStr),
						p.dim(totStr),
						p.dim(bar),
						p.dim(padLeftVisible(report.FormatBytes(r.sessionRX, s.rawBytes), 10)),
						p.dim(padLeftVisible(report.FormatBytes(r.sessionTX, s.rawBytes), 10)),
					)
				} else {
					rowContent = fmt.Sprintf(" %s  %s  %s  %s  %s",
						p.dim(appStr),
						p.dim(rxStr),
						p.dim(txStr),
						p.dim(totStr),
						p.dim(bar),
					)
				}
			} else {
				if showSessionCols {
					rowContent = fmt.Sprintf(" %s  %s  %s  %s  %s  %s  %s",
						appStr,
						p.rx(rxStr, r.rxRate),
						p.tx(txStr, r.txRate),
						totStr,
						p.activity(ratio, bar),
						padLeftVisible(report.FormatBytes(r.sessionRX, s.rawBytes), 10),
						padLeftVisible(report.FormatBytes(r.sessionTX, s.rawBytes), 10),
					)
				} else {
					rowContent = fmt.Sprintf(" %s  %s  %s  %s  %s",
						appStr,
						p.rx(rxStr, r.rxRate),
						p.tx(txStr, r.txRate),
						totStr,
						p.activity(ratio, bar),
					)
				}
			}
			lines = append(lines, p.frame("│")+fitVisible(rowContent, innerW)+p.frame("│"))
		}
	}

	lines = append(lines, p.frame("╰"+repeatStr("─", innerW)+"╯"))

	var footer string
	pauseBadge := ""
	if s.paused {
		pauseBadge = " [PAUSED]"
	}
	if s.interactive {
		footer = fmt.Sprintf(" %s%s │ [s] Sort:%s  [p] Proto:%s  [w] Scope:%s  [Space] Pause  [r] Reset  [q] Quit",
			tick.Timestamp.Local().Format("15:04:05"),
			pauseBadge,
			sortLabel,
			protoLabel,
			scopeLabel,
		)
	} else {
		footer = fmt.Sprintf(" %s%s │ Sort: %s │ Interval: %s │ Ctrl+C to quit",
			tick.Timestamp.Local().Format("15:04:05"),
			pauseBadge,
			sortLabel,
			intervalLabel,
		)
	}
	lines = append(lines, p.dim(truncateVisible(footer, cols)))

	var buf bytes.Buffer
	buf.WriteString("\033[H")
	for _, ln := range lines {
		buf.WriteString(ln)
		buf.WriteString("\033[K\n")
	}
	buf.WriteString("\033[J")
	return buf.Bytes()
}

func appendHistory(hist []uint64, v uint64, maxLen int) []uint64 {
	hist = append(hist, v)
	if len(hist) > maxLen {
		hist = hist[len(hist)-maxLen:]
	}
	return hist
}

func renderSparkline(vals []uint64, width int) string {
	if width <= 0 {
		return ""
	}
	if len(vals) > width {
		vals = vals[len(vals)-width:]
	}
	var maxVal uint64
	for _, v := range vals {
		if v > maxVal {
			maxVal = v
		}
	}
	var b strings.Builder
	pad := width - len(vals)
	for i := 0; i < pad; i++ {
		b.WriteRune(sparkBlocks[0])
	}
	for _, v := range vals {
		if maxVal == 0 || v == 0 {
			b.WriteRune(sparkBlocks[0])
			continue
		}
		idx := int((float64(v) / float64(maxVal)) * float64(len(sparkBlocks)-1))
		if idx < 0 {
			idx = 0
		}
		if idx >= len(sparkBlocks) {
			idx = len(sparkBlocks) - 1
		}
		b.WriteRune(sparkBlocks[idx])
	}
	return b.String()
}

func renderActivityBar(ratio float64, width int) string {
	if width <= 0 {
		return ""
	}
	if ratio < 0 {
		ratio = 0
	}
	if ratio > 1 {
		ratio = 1
	}
	filled := int(ratio*float64(width) + 0.5)
	if filled > width {
		filled = width
	}
	if filled < 0 {
		filled = 0
	}
	return repeatStr("█", filled) + repeatStr("░", width-filled)
}

func repeatStr(s string, count int) string {
	if count <= 0 {
		return ""
	}
	return strings.Repeat(s, count)
}

func stripANSI(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\033' && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < '@' || s[j] > '~') {
				j++
			}
			if j < len(s) {
				i = j
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func visibleLen(s string) int {
	return utf8.RuneCountInString(stripANSI(s))
}

func truncateVisible(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if visibleLen(s) <= maxWidth {
		return s
	}
	// Strip ANSI only if truncation is actually needed so plain truncation never leaves dangling escapes.
	plain := []rune(stripANSI(s))
	if len(plain) <= maxWidth {
		return string(plain)
	}
	if maxWidth <= 1 {
		return string(plain[:maxWidth])
	}
	return string(plain[:maxWidth-1]) + "…"
}

func fitVisible(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = truncateVisible(s, width)
	pad := width - visibleLen(s)
	if pad > 0 {
		return s + repeatStr(" ", pad)
	}
	return s
}

func padRightVisible(s string, width int) string {
	if width <= 0 {
		return ""
	}
	pad := width - visibleLen(s)
	if pad > 0 {
		return s + repeatStr(" ", pad)
	}
	return s
}

func padLeftVisible(s string, width int) string {
	if width <= 0 {
		return ""
	}
	pad := width - visibleLen(s)
	if pad > 0 {
		return repeatStr(" ", pad) + s
	}
	return s
}

func formatRate(b uint64, raw bool) string {
	return report.FormatBytes(b, raw) + "/s"
}
