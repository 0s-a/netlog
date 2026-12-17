package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/husam/netlog/internal/ipc"
	"github.com/husam/netlog/internal/report"
	"golang.org/x/sys/unix"
)

const (
	defaultTermCols = 100
	defaultTermRows = 30
	sparklineWidth  = 24
	activityWidth   = 8
)

var sparkBlocks = []rune("▁▂▃▄▅▆▇█")

type sessionAppTotals struct {
	rx uint64
	tx uint64
}

type liveRow struct {
	app       string
	proto     string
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
	bootMode     bool
	unitBits     bool
	hideIdle     bool
	searchMode   bool
	filterText   string
	selectedIdx  int
	scrollOffset int
	showDetail   bool
	showHelp     bool
	interval     time.Duration
	sessionByApp map[string]sessionAppTotals
	sessionRX    uint64
	sessionTX    uint64
	bootByApp    map[string]sessionAppTotals
	bootRX       uint64
	bootTX       uint64
	seenIfaces   map[string]bool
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
		bootByApp:    make(map[string]sessionAppTotals),
		seenIfaces:   make(map[string]bool),
	}
}

func (s *liveSession) SetBootBaseline(byApp map[string]sessionAppTotals, rx, tx uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bootByApp = byApp
	s.bootRX = rx
	s.bootTX = tx
}

func (s *liveSession) Redraw(out io.Writer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastTick == nil || s.stream || s.jsonOut {
		return
	}
	rows, totalRX, totalTX := s.computeRowsLocked(*s.lastTick)
	cols, termRows := s.getTermSize(out)
	_, _ = out.Write(s.buildTUIFrame(*s.lastTick, rows, totalRX, totalTX, cols, termRows))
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
		if sample.Iface != "" && sample.Iface != "unknown" {
			s.seenIfaces[sample.Iface] = true
		}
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
		rx     uint64
		tx     uint64
		hasTCP bool
		hasUDP bool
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
		switch sample.Proto {
		case "tcp":
			a.hasTCP = true
		case "udp":
			a.hasUDP = true
		}
		byApp[sample.App] = a
		totalRX += sample.RXBytes
		totalTX += sample.TXBytes
	}

	div := uint64(1)
	if s.interval > time.Second {
		div = uint64(s.interval / time.Second)
	}
	totalRX /= div
	totalTX /= div

	allApps := make(map[string]struct{}, len(s.sessionByApp)+len(s.bootByApp))
	for app := range s.sessionByApp {
		allApps[app] = struct{}{}
	}
	if s.bootMode {
		for app := range s.bootByApp {
			allApps[app] = struct{}{}
		}
	}

	filterLower := strings.ToLower(strings.TrimSpace(s.filterText))
	rows := make([]liveRow, 0, len(allApps))
	for app := range allApps {
		if filterLower != "" && !strings.Contains(strings.ToLower(app), filterLower) {
			continue
		}
		a := byApp[app]
		rxRate := a.rx / div
		txRate := a.tx / div
		totalRate := rxRate + txRate
		if s.hideIdle && totalRate == 0 {
			continue
		}
		st := s.sessionByApp[app]
		sessRX, sessTX := st.rx, st.tx
		if s.bootMode {
			bt := s.bootByApp[app]
			sessRX += bt.rx
			sessTX += bt.tx
		}
		protoStr := "-"
		switch {
		case a.hasTCP && a.hasUDP:
			protoStr = "tcp/udp"
		case a.hasTCP:
			protoStr = "tcp"
		case a.hasUDP:
			protoStr = "udp"
		}
		rows = append(rows, liveRow{
			app:       app,
			proto:     protoStr,
			rxRate:    rxRate,
			txRate:    txRate,
			totalRate: totalRate,
			sessionRX: sessRX,
			sessionTX: sessTX,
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

	if b == 0x03 {
		return true
	}

	if s.searchMode {
		switch b {
		case 0x1b:
			s.searchMode = false
			s.filterText = ""
			s.selectedIdx = 0
			s.scrollOffset = 0
		case '\r', '\n':
			s.searchMode = false
		case 0x7f, 0x08:
			if len(s.filterText) > 0 {
				_, size := utf8.DecodeLastRuneInString(s.filterText)
				s.filterText = s.filterText[:len(s.filterText)-size]
			}
			s.selectedIdx = 0
			s.scrollOffset = 0
		default:
			if b >= 0x20 && b <= 0x7e {
				s.filterText += string(b)
				s.selectedIdx = 0
				s.scrollOffset = 0
			}
		}
		if s.lastTick != nil && !s.stream && !s.jsonOut {
			rows, totalRX, totalTX := s.computeRowsLocked(*s.lastTick)
			cols, termRows := s.getTermSize(out)
			_, _ = out.Write(s.buildTUIFrame(*s.lastTick, rows, totalRX, totalTX, cols, termRows))
		}
		return false
	}

	changed := false
	switch b {
	case 'q', 'Q':
		return true
	case 0x1b:
		if s.showHelp {
			s.showHelp = false
			changed = true
		} else if s.showDetail {
			s.showDetail = false
			changed = true
		} else if s.filterText != "" {
			s.filterText = ""
			s.selectedIdx = 0
			s.scrollOffset = 0
			changed = true
		} else {
			return true
		}
	case '/':
		s.searchMode = true
		changed = true
	case '?':
		s.showHelp = !s.showHelp
		changed = true
	case '\r', '\n':
		s.showDetail = !s.showDetail
		changed = true
	case keyUp, 'k', 'K':
		if s.selectedIdx > 0 {
			s.selectedIdx--
		}
		changed = true
	case keyDown, 'j', 'J':
		s.selectedIdx++
		changed = true
	case 's', 'S':
		s.sortBy = cycleOption(s.sortBy, []string{"total", "rx", "tx", "name"})
		changed = true
	case 'p', 'P':
		s.proto = cycleOption(s.proto, []string{"all", "tcp", "udp"})
		changed = true
	case 'w', 'W':
		s.scope = cycleOption(s.scope, []string{"wan", "lan", "all"})
		changed = true
	case 'i', 'I':
		ifaces := make([]string, 0, len(s.seenIfaces)+1)
		ifaces = append(ifaces, "")
		for name := range s.seenIfaces {
			ifaces = append(ifaces, name)
		}
		sort.Strings(ifaces[1:])
		s.iface = cycleOption(s.iface, ifaces)
		changed = true
	case 't', 'T':
		s.bootMode = !s.bootMode
		changed = true
	case 'u', 'U':
		s.unitBits = !s.unitBits
		changed = true
	case 'z', 'Z':
		s.hideIdle = !s.hideIdle
		s.selectedIdx = 0
		s.scrollOffset = 0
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
		if s.paused {
			s.lastTick = &ipc.LiveTick{Timestamp: time.Now()}
		}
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
		fmt.Fprintln(tw, "APP\tPROTO\tRX/s\tTX/s\tTOTAL/s\tSESSION")
	}
	for _, r := range rows {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			r.app,
			r.proto,
			s.fmtRate(r.rxRate),
			s.fmtRate(r.txRate),
			s.fmtRate(r.totalRate),
			report.FormatBytes(r.sessionRX+r.sessionTX, s.rawBytes),
		)
	}
	sessRX, sessTX := s.effectiveSessionTotalsLocked()
	fmt.Fprintf(tw, "TOTAL\t\t%s\t%s\t%s\t%s\n",
		s.fmtRate(totalRX),
		s.fmtRate(totalTX),
		s.fmtRate(totalRX+totalTX),
		report.FormatBytes(sessRX+sessTX, s.rawBytes),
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
		scopeLabel = "all"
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

		rxVal := padLeftVisible(s.fmtRate(totalRX), 11)
		txVal := padLeftVisible(s.fmtRate(totalTX), 11)
		totVal := padLeftVisible(s.fmtRate(totalRX+totalTX), 11)
		peakVal := s.fmtRate(s.peakTotal)
		sparkScale := maxSlice(append(append([]uint64(nil), s.rxHistory...), s.txHistory...))

		rxSpark := renderSparkline(s.rxHistory, sparkLen)
		txSpark := renderSparkline(s.txHistory, sparkLen)

		l1 := "  " + p.rx("▼ RX:  "+rxVal, totalRX) + "  " + p.rx(rxSpark, totalRX)
		l2 := "  " + p.tx("▲ TX:  "+txVal, totalTX) + "  " + p.tx(txSpark, totalTX)
		l3 := "  " + p.title("Σ TOT: "+totVal) + "  " + p.dim("Peak: "+peakVal+" │ scale: "+s.fmtRate(sparkScale))

		sessRX, sessTX := s.effectiveSessionTotalsLocked()
		sessLabel := "Live"
		if s.bootMode {
			sessLabel = "Boot"
		}
		r1 := fmt.Sprintf("  Interface : %s", ifaceLabel)
		r2 := fmt.Sprintf("  Scope     : %s  %s Proto: %s", scopeLabel, p.frame("│"), protoLabel)
		r3 := fmt.Sprintf("  %-10s: %s  %s",
			sessLabel,
			p.rx("▼ "+report.FormatBytes(sessRX, s.rawBytes), sessRX),
			p.tx("▲ "+report.FormatBytes(sessTX, s.rawBytes), sessTX))

		lines = append(lines,
			p.frame("│")+fitVisible(l1, leftInner)+p.frame("│")+fitVisible(r1, rightInner)+p.frame("│"),
			p.frame("│")+fitVisible(l2, leftInner)+p.frame("│")+fitVisible(r2, rightInner)+p.frame("│"),
			p.frame("│")+fitVisible(l3, leftInner)+p.frame("│")+fitVisible(r3, rightInner)+p.frame("│"),
			p.frame("╰"+repeatStr("─", leftInner)+"┴"+repeatStr("─", rightInner)+"╯"),
		)
	} else {
		inner := cols - 2
		title := " ⇅ netlog top "
		sessRX, sessTX := s.effectiveSessionTotalsLocked()
		lines = append(lines,
			p.frame("╭─")+p.title(title)+p.frame(repeatStr("─", inner-visibleLen(title)-1)+"╮"),
			p.frame("│")+fitVisible(fmt.Sprintf(" %s  %s  %s",
				p.rx("▼ "+s.fmtRate(totalRX), totalRX),
				p.tx("▲ "+s.fmtRate(totalTX), totalTX),
				p.title("Σ "+s.fmtRate(totalRX+totalTX))), inner)+p.frame("│"),
			p.frame("│")+fitVisible(fmt.Sprintf(" %s │ %s/%s │ Sess: ▼%s ▲%s",
				ifaceLabel, scopeLabel, protoLabel,
				report.FormatBytes(sessRX, s.rawBytes),
				report.FormatBytes(sessTX, s.rawBytes)), inner)+p.frame("│"),
			p.frame("╰"+repeatStr("─", inner)+"╯"),
		)
	}

	// Middle panel: Active Applications
	innerW := cols - 2
	appsTitle := fmt.Sprintf(" ACTIVE APPLICATIONS (%d) ", len(rows))
	if s.filterText != "" {
		appsTitle = fmt.Sprintf(" ACTIVE APPLICATIONS (%d) [/%s] ", len(rows), s.filterText)
	}
	if visibleLen(appsTitle) > innerW-1 {
		appsTitle = truncateVisible(appsTitle, innerW-1)
	}
	lines = append(lines, p.frame("╭─")+p.title(appsTitle)+p.frame(repeatStr("─", innerW-visibleLen(appsTitle)-1)+"╮"))

	showSessionCols := cols >= 102
	showProtoCol := cols >= 78
	appColW := 18
	if cols < 70 {
		appColW = 12
	} else if showSessionCols && cols > 112 {
		appColW += cols - 112
		if appColW > 28 {
			appColW = 28
		}
	}

	if !s.noHeader {
		hdr := " " + padRightVisible("APP", appColW)
		if showProtoCol {
			hdr += "  " + padRightVisible("PROTO", 7)
		}
		hdr += fmt.Sprintf("  %s  %s  %s  %s",
			padLeftVisible("RX/s", 11),
			padLeftVisible("TX/s", 11),
			padLeftVisible("TOTAL/s", 11),
			padRightVisible("ACTIVITY", activityWidth),
		)
		if showSessionCols {
			hdr += fmt.Sprintf("  %s  %s",
				padLeftVisible("SESSION RX", 10),
				padLeftVisible("SESSION TX", 10),
			)
		}
		lines = append(lines,
			p.frame("│")+p.title(fitVisible(hdr, innerW))+p.frame("│"),
			p.frame("│")+" "+p.frame(repeatStr("─", innerW-2))+" "+p.frame("│"),
		)
	}

	// Clamp selection & scroll window
	if len(rows) == 0 {
		s.selectedIdx = 0
		s.scrollOffset = 0
	} else {
		if s.selectedIdx >= len(rows) {
			s.selectedIdx = len(rows) - 1
		}
		if s.selectedIdx < 0 {
			s.selectedIdx = 0
		}
	}

	detailLines := 0
	if s.showDetail && len(rows) > 0 {
		detailLines = 4
	}
	helpLines := 0
	if s.showHelp {
		helpLines = 3
	}

	reserved := len(lines) + 2 + detailLines + helpLines
	maxRows := termRows - reserved
	if maxRows < 1 {
		maxRows = 1
	}
	if s.selectedIdx < s.scrollOffset {
		s.scrollOffset = s.selectedIdx
	}
	if s.selectedIdx >= s.scrollOffset+maxRows {
		s.scrollOffset = s.selectedIdx - maxRows + 1
	}
	if s.scrollOffset < 0 {
		s.scrollOffset = 0
	}

	endIdx := s.scrollOffset + maxRows
	if endIdx > len(rows) {
		endIdx = len(rows)
	}
	visibleRows := rows[s.scrollOffset:endIdx]

	totalRateAll := totalRX + totalTX
	if len(visibleRows) == 0 {
		msg := " Waiting for traffic..."
		if s.filterText != "" || s.hideIdle {
			msg = " No applications match current filter."
		}
		lines = append(lines, p.frame("│")+fitVisible(p.dim(msg), innerW)+p.frame("│"))
	} else {
		for idx, r := range visibleRows {
			absIdx := s.scrollOffset + idx
			isSelected := s.interactive && absIdx == s.selectedIdx
			ratio := 0.0
			if totalRateAll > 0 {
				ratio = float64(r.totalRate) / float64(totalRateAll)
			}
			bar := renderActivityBar(ratio, activityWidth)

			prefix := " "
			if isSelected {
				prefix = ">"
			}
			appStr := padRightVisible(truncateVisible(r.app, appColW), appColW)
			protoStr := padRightVisible(r.proto, 7)
			rxStr := padLeftVisible(s.fmtRate(r.rxRate), 11)
			txStr := padLeftVisible(s.fmtRate(r.txRate), 11)
			totStr := padLeftVisible(s.fmtRate(r.totalRate), 11)

			var rowContent string
			if r.totalRate == 0 && !isSelected {
				rowContent = prefix + p.dim(appStr)
				if showProtoCol {
					rowContent += "  " + p.dim(protoStr)
				}
				rowContent += fmt.Sprintf("  %s  %s  %s  %s",
					p.dim(rxStr), p.dim(txStr), p.dim(totStr), p.dim(bar))
				if showSessionCols {
					rowContent += fmt.Sprintf("  %s  %s",
						p.dim(padLeftVisible(report.FormatBytes(r.sessionRX, s.rawBytes), 10)),
						p.dim(padLeftVisible(report.FormatBytes(r.sessionTX, s.rawBytes), 10)),
					)
				}
			} else {
				rowContent = prefix + appStr
				if showProtoCol {
					rowContent += "  " + p.dim(protoStr)
				}
				rowContent += fmt.Sprintf("  %s  %s  %s  %s",
					p.rx(rxStr, r.rxRate),
					p.tx(txStr, r.txRate),
					totStr,
					p.activity(ratio, bar),
				)
				if showSessionCols {
					rowContent += fmt.Sprintf("  %s  %s",
						padLeftVisible(report.FormatBytes(r.sessionRX, s.rawBytes), 10),
						padLeftVisible(report.FormatBytes(r.sessionTX, s.rawBytes), 10),
					)
				}
			}
			fitted := fitVisible(rowContent, innerW)
			if isSelected && s.useColor {
				fitted = "\033[7m" + stripANSI(fitted) + "\033[0m"
			}
			lines = append(lines, p.frame("│")+fitted+p.frame("│"))
		}
	}

	lines = append(lines, p.frame("╰"+repeatStr("─", innerW)+"╯"))

	if s.showDetail && len(rows) > 0 {
		sel := rows[s.selectedIdx]
		lines = append(lines, s.renderDetailPanel(tick, sel.app, innerW, p)...)
	}
	if s.showHelp {
		lines = append(lines,
			p.frame("╭─")+p.title(" KEYBOARD SHORTCUTS ")+p.frame(repeatStr("─", innerW-21)+"╮"),
			p.frame("│")+fitVisible(" [/] Search  [↑/↓/j/k] Select  [Enter] Details  [s] Sort  [p] Proto  [w] Scope  [i] Iface", innerW)+p.frame("│"),
			p.frame("│")+fitVisible(" [t] Live/Boot  [u] B/s↔bps  [z] Hide Idle  [Space] Pause  [r] Reset  [?] Help  [q] Quit", innerW)+p.frame("│"),
			p.frame("╰"+repeatStr("─", innerW)+"╯"),
		)
	}

	var footer string
	pauseBadge := ""
	if s.paused {
		pauseBadge = " [PAUSED]"
	}
	if s.searchMode {
		footer = fmt.Sprintf(" Filter: /%s_  ([Enter] apply, [Esc] clear)", s.filterText)
	} else if s.interactive {
		unitLabel := "B/s"
		if s.unitBits {
			unitLabel = "bps"
		}
		footer = fmt.Sprintf(" %s%s │ [s] Sort:%s  [p] Proto:%s  [w] Scope:%s  [i] Iface:%s  [t] %s  [u] %s  [/] Filter  [?] Help  [q] Quit",
			tick.Timestamp.Local().Format("15:04:05"),
			pauseBadge,
			sortLabel,
			protoLabel,
			scopeLabel,
			ifaceLabel,
			func() string {
				if s.bootMode {
					return "Boot"
				}
				return "Live"
			}(),
			unitLabel,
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

func (s *liveSession) effectiveSessionTotalsLocked() (uint64, uint64) {
	rx, tx := s.sessionRX, s.sessionTX
	if s.bootMode {
		rx += s.bootRX
		tx += s.bootTX
	}
	return rx, tx
}

func (s *liveSession) fmtRate(b uint64) string {
	if s.unitBits {
		return formatBitsRate(b, s.rawBytes)
	}
	return formatRate(b, s.rawBytes)
}

func (s *liveSession) renderDetailPanel(tick ipc.LiveTick, app string, innerW int, p ansiPalette) []string {
	var tcpRX, tcpTX, udpRX, udpTX, wanTotal, lanTotal uint64
	ifaces := make(map[string]uint64)
	for _, sm := range tick.Samples {
		if sm.App != app {
			continue
		}
		tot := sm.RXBytes + sm.TXBytes
		if sm.Proto == "tcp" {
			tcpRX += sm.RXBytes
			tcpTX += sm.TXBytes
		} else if sm.Proto == "udp" {
			udpRX += sm.RXBytes
			udpTX += sm.TXBytes
		}
		if sm.IsLAN {
			lanTotal += tot
		} else {
			wanTotal += tot
		}
		if sm.Iface != "" {
			ifaces[sm.Iface] += tot
		}
	}
	var ifList []string
	for name, tot := range ifaces {
		ifList = append(ifList, fmt.Sprintf("%s:%s", name, s.fmtRate(tot)))
	}
	sort.Strings(ifList)
	ifStr := "none"
	if len(ifList) > 0 {
		ifStr = strings.Join(ifList, ", ")
	}
	title := fmt.Sprintf(" DETAILS: %s ", app)
	if visibleLen(title) > innerW-1 {
		title = truncateVisible(title, innerW-1)
	}
	line1 := fmt.Sprintf("  TCP: ▼%s ▲%s  │  UDP: ▼%s ▲%s",
		s.fmtRate(tcpRX), s.fmtRate(tcpTX), s.fmtRate(udpRX), s.fmtRate(udpTX))
	line2 := fmt.Sprintf("  WAN: %s  │  LAN: %s  │  Ifaces: %s",
		s.fmtRate(wanTotal), s.fmtRate(lanTotal), ifStr)
	return []string{
		p.frame("╭─") + p.title(title) + p.frame(repeatStr("─", innerW-visibleLen(title)-1)+"╮"),
		p.frame("│") + fitVisible(line1, innerW) + p.frame("│"),
		p.frame("│") + fitVisible(line2, innerW) + p.frame("│"),
		p.frame("╰" + repeatStr("─", innerW) + "╯"),
	}
}

func maxSlice(vals []uint64) uint64 {
	var m uint64
	for _, v := range vals {
		if v > m {
			m = v
		}
	}
	return m
}

func formatBitsRate(bytesPerSec uint64, raw bool) string {
	bits := bytesPerSec * 8
	if raw {
		return fmt.Sprintf("%d bps", bits)
	}
	const unit = 1000.0
	f := float64(bits)
	if f < unit {
		return fmt.Sprintf("%d bps", bits)
	}
	units := []string{"Kbps", "Mbps", "Gbps", "Tbps"}
	idx := -1
	for f >= unit && idx < len(units)-1 {
		f /= unit
		idx++
	}
	return fmt.Sprintf("%.2f %s", f, units[idx])
}

func formatRate(b uint64, raw bool) string {
	return report.FormatBytes(b, raw) + "/s"
}
