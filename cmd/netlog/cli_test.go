package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/husam/netlog/internal/ipc"
	"github.com/husam/netlog/internal/report"
	"github.com/husam/netlog/internal/storage"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func seedTestDB(t *testing.T) string {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "netlog.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	now := time.Now().Truncate(time.Hour)
	hourTS := storage.HourBucket(now)

	records := []storage.TrafficRecord{
		{
			HourTS:  hourTS,
			AppName: "firefox",
			RXBytes: 1000,
			TXBytes: 500,
		},
		{
			HourTS:  hourTS,
			AppName: "curl",
			RXBytes: 200,
			TXBytes: 100,
		},
	}

	if err := store.UpsertBatch(ctx, records); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}

	return dbPath
}

func TestCLI_TodayJSON(t *testing.T) {
	dbPath := seedTestDB(t)
	var buf bytes.Buffer
	nowFn := func() time.Time { return time.Now() }

	rootCmd := NewRootCmd(nowFn, &buf)
	rootCmd.SetArgs([]string{"today", "--db", dbPath, "-f", "json"})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("today command failed: %v", err)
	}

	var summary report.SummaryReport
	if err := json.Unmarshal(buf.Bytes(), &summary); err != nil {
		t.Fatalf("failed to unmarshal JSON output %q: %v", buf.String(), err)
	}

	if len(summary.Apps) != 2 {
		t.Fatalf("expected 2 apps in summary, got %d", len(summary.Apps))
	}
}

func TestCLI_ReportCSV(t *testing.T) {
	dbPath := seedTestDB(t)
	var buf bytes.Buffer
	nowFn := func() time.Time { return time.Now() }

	rootCmd := NewRootCmd(nowFn, &buf)
	rootCmd.SetArgs([]string{"report", "--db", dbPath, "--days", "7", "--format", "csv"})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("report command failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "app,proto,rx_bytes,tx_bytes,total_bytes") {
		t.Fatalf("expected CSV header, got %q", output)
	}
	if !strings.Contains(output, "firefox") || !strings.Contains(output, "curl") {
		t.Fatalf("expected firefox and curl in CSV output, got %q", output)
	}
}

func TestCLI_AppHourlyJSON(t *testing.T) {
	dbPath := seedTestDB(t)
	var buf bytes.Buffer
	nowFn := func() time.Time { return time.Now() }

	rootCmd := NewRootCmd(nowFn, &buf)
	rootCmd.SetArgs([]string{"app", "firefox", "--db", dbPath, "--by", "hour", "-f", "json"})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("app command failed: %v", err)
	}

	var appRep report.AppReport
	if err := json.Unmarshal(buf.Bytes(), &appRep); err != nil {
		t.Fatalf("failed to unmarshal AppReport JSON %q: %v", buf.String(), err)
	}

	if appRep.App != "firefox" {
		t.Fatalf("expected app name 'firefox', got %q", appRep.App)
	}
}

func TestCLI_FlagValidationErrors(t *testing.T) {
	nowFn := func() time.Time { return time.Now() }
	missingDB := filepath.Join(t.TempDir(), "missing.db")

	cases := [][]string{
		{"today", "--db", missingDB, "-f", "xml"},
		{"today", "--db", missingDB, "-s", "invalid"},
		{"today", "--db", missingDB, "-p", "icmp"},
		{"today", "--db", missingDB, "-o", "invalid"},
		{"report", "--days", "7", "--month", "2026-12"},
		{"report", "--db", missingDB, "--days", "7", "--month", "2026-12"},
		{"report", "--db", missingDB, "-s", "invalid"},
		{"app", "firefox", "--db", missingDB, "30m"},
		{"app", "firefox", "--db", missingDB, "-p", "icmp"},
		{"boot", "--db", missingDB, "-l", "0"},
		{"boot", "--db", missingDB, "5"},
		{"boot", "--db", missingDB, "abc"},
	}

	for _, args := range cases {
		var buf bytes.Buffer
		cmd := NewRootCmd(nowFn, &buf)
		cmd.SetArgs(args)
		err := cmd.Execute()
		if err == nil || exitCodeFor(err) != exitUsage {
			t.Fatalf("expected exitUsage (2) for %v, got err=%v code=%d", args, err, exitCodeFor(err))
		}
	}
}

func TestLiveSession_RenderTickAndCumulativeSession(t *testing.T) {
	sess := newLiveSession("wlan0", "wan", 0, true, false, false)

	var out bytes.Buffer
	err := sess.RenderTick(&out, ipc.LiveTick{
		Timestamp: time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC),
		Samples: []ipc.LiveSample{
			{App: "firefox", Iface: "wlan0", RXBytes: 2048, TXBytes: 1024},
			{App: "curl", Iface: "eth0", RXBytes: 4096, TXBytes: 0},
		},
	})
	if err != nil {
		t.Fatalf("RenderTick 1: %v", err)
	}
	if strings.Contains(out.String(), "\033[H\033[2J") {
		t.Fatalf("expected --stream mode not to emit clear screen ANSI sequence")
	}
	if strings.Contains(out.String(), "curl") {
		t.Fatalf("expected eth0 sample to be filtered out when iface=wlan0, got %q", out.String())
	}
	if !strings.Contains(out.String(), "SESSION") || !strings.Contains(out.String(), "3.00 KB") {
		t.Fatalf("expected cumulative session 3.00 KB, got %q", out.String())
	}

	out.Reset()
	err = sess.RenderTick(&out, ipc.LiveTick{
		Timestamp: time.Date(2026, 12, 16, 12, 0, 1, 0, time.UTC),
		Samples: []ipc.LiveSample{
			{App: "firefox", Iface: "wlan0", RXBytes: 1024, TXBytes: 0},
		},
	})
	if err != nil {
		t.Fatalf("RenderTick 2: %v", err)
	}
	if !strings.Contains(out.String(), "4.00 KB") {
		t.Fatalf("expected cumulative session 4.00 KB on second tick, got %q", out.String())
	}
}

func TestCLI_TopAliasRegistered(t *testing.T) {
	var buf bytes.Buffer
	rootCmd := NewRootCmd(time.Now, &buf)
	cmd, _, err := rootCmd.Find([]string{"live"})
	if err != nil {
		t.Fatalf("Find(live): %v", err)
	}
	if cmd == nil || cmd.Name() != "top" {
		t.Fatalf("expected 'live' alias to resolve to 'top', got %v", cmd)
	}
}

func TestCLI_DoctorJSON(t *testing.T) {
	dbPath := seedTestDB(t)
	missingSock := filepath.Join(t.TempDir(), "missing.sock")

	var buf bytes.Buffer
	rootCmd := NewRootCmd(time.Now, &buf)
	rootCmd.SetArgs([]string{"doctor", "--db", dbPath, "--socket", missingSock, "-f", "json"})

	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("doctor --json failed: %v", err)
	}

	var rep doctorReport
	if err := json.Unmarshal(buf.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal doctorReport: %v", err)
	}
	var foundDB, foundSock bool
	for _, c := range rep.Checks {
		if c.Name == "database" {
			foundDB = true
			if c.Status != "PASS" {
				t.Fatalf("expected database check PASS, got %+v", c)
			}
		}
		if c.Name == "daemon_socket" {
			foundSock = true
			if c.Status != "WARN" {
				t.Fatalf("expected missing socket check WARN, got %+v", c)
			}
		}
	}
	if !foundDB || !foundSock {
		t.Fatalf("expected database and daemon_socket checks in %+v", rep.Checks)
	}
}

func TestCLI_Completion(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish"} {
		var buf bytes.Buffer
		rootCmd := NewRootCmd(time.Now, &buf)
		rootCmd.SetArgs([]string{"completion", shell})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("completion %s failed: %v", shell, err)
		}
		if buf.Len() == 0 {
			t.Fatalf("completion %s produced empty output", shell)
		}
	}

	var buf bytes.Buffer
	rootCmd := NewRootCmd(time.Now, &buf)
	rootCmd.SetArgs([]string{"completion", "powershell"})
	if err := rootCmd.Execute(); err == nil {
		t.Fatal("expected error for unsupported shell powershell")
	}
}

func TestCLI_ScopeFiltering(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "netlog.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	hourTS := storage.HourBucket(time.Now())
	if err := store.UpsertBatch(context.Background(), []storage.TrafficRecord{
		{HourTS: hourTS, AppName: "firefox", Iface: "wlan0", IsLAN: false, RXBytes: 1000, TXBytes: 200},
		{HourTS: hourTS, AppName: "rsync", Iface: "eth0", IsLAN: true, RXBytes: 9000, TXBytes: 3000},
	}); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}
	_ = store.Close()

	runToday := func(scope string) report.SummaryReport {
		var out bytes.Buffer
		cmd := NewRootCmd(time.Now, &out)
		cmd.SetArgs([]string{"today", "--db", dbPath, "--scope", scope, "-f", "json"})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("today --scope %s failed: %v", scope, err)
		}
		var rep report.SummaryReport
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		return rep
	}

	wan := runToday("wan")
	if len(wan.Apps) != 1 || wan.Apps[0].App != "firefox" {
		t.Fatalf("expected only firefox in wan scope, got %+v", wan.Apps)
	}
	lan := runToday("lan")
	if len(lan.Apps) != 1 || lan.Apps[0].App != "rsync" {
		t.Fatalf("expected only rsync in lan scope, got %+v", lan.Apps)
	}
	all := runToday("all")
	if len(all.Apps) != 2 {
		t.Fatalf("expected 2 apps in all scope, got %+v", all.Apps)
	}

	var out bytes.Buffer
	bad := NewRootCmd(time.Now, &out)
	bad.SetArgs([]string{"today", "--db", dbPath, "--scope", "invalid"})
	if err := bad.Execute(); err == nil {
		t.Fatal("expected error for invalid --scope")
	}
}

func TestCLI_ProtoAndChart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "netlog.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	hourTS := storage.HourBucket(time.Now())
	if err := store.UpsertBatch(context.Background(), []storage.TrafficRecord{
		{HourTS: hourTS, AppName: "firefox", Iface: "wlan0", IsLAN: false, Proto: "tcp", RXBytes: 750, TXBytes: 250},
		{HourTS: hourTS, AppName: "firefox", Iface: "wlan0", IsLAN: false, Proto: "udp", RXBytes: 400, TXBytes: 100},
	}); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}
	_ = store.Close()

	var out bytes.Buffer
	cmd := NewRootCmd(time.Now, &out)
	cmd.SetArgs([]string{"today", "--db", dbPath, "--proto", "tcp", "--chart"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("today --proto tcp --chart failed: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "SHARE") || !strings.Contains(got, "100.0%") || !strings.Contains(got, "firefox") {
		t.Fatalf("unexpected chart output:\n%s", got)
	}

	out.Reset()
	cmdUDP := NewRootCmd(time.Now, &out)
	cmdUDP.SetArgs([]string{"today", "--db", dbPath, "--proto", "udp", "-f", "json"})
	if err := cmdUDP.Execute(); err != nil {
		t.Fatalf("today --proto udp --json failed: %v", err)
	}
	var rep report.SummaryReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if rep.Total.TotalBytes != 500 {
		t.Fatalf("expected 500 UDP bytes, got %d", rep.Total.TotalBytes)
	}
}

func TestCLI_HelpGroupsAndDefaultToday(t *testing.T) {
	var helpBuf bytes.Buffer
	rootCmd := NewRootCmd(time.Now, &helpBuf)
	rootCmd.SetOut(&helpBuf)
	rootCmd.SetArgs([]string{"--help"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("--help failed: %v", err)
	}
	help := helpBuf.String()
	for _, g := range []string{"MONITORING & REPORTS", "SYSTEM", "Additional Commands:"} {
		if !strings.Contains(help, g) {
			t.Fatalf("expected help output to contain group %q, got:\n%s", g, help)
		}
	}

	dbPath := seedTestDB(t)
	var out bytes.Buffer
	defCmd := NewRootCmd(time.Now, &out)
	defCmd.SetArgs([]string{"--db", dbPath, "-f", "json"})
	if err := defCmd.Execute(); err != nil {
		t.Fatalf("default root command failed: %v", err)
	}
	var rep report.SummaryReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal default root output: %v", err)
	}
	if len(rep.Apps) != 2 {
		t.Fatalf("expected 2 apps from default root today summary, got %d", len(rep.Apps))
	}
}

func TestCLI_SortLastNoHeaderAndEnv(t *testing.T) {
	dbPath := seedTestDB(t)

	var out bytes.Buffer
	cmd := NewRootCmd(time.Now, &out)
	cmd.SetArgs([]string{"report", "--db", dbPath, "--last", "24h", "-o", "name", "-f", "csv", "--no-header"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("report --last 24h failed: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 CSV rows without header, got %d: %q", len(lines), out.String())
	}
	if !strings.HasPrefix(lines[0], "curl,") || !strings.HasPrefix(lines[1], "firefox,") {
		t.Fatalf("expected alphabetical name sort (curl, firefox), got %v", lines)
	}

	t.Setenv("NETLOG_FORMAT", "json")
	out.Reset()
	envCmd := NewRootCmd(time.Now, &out)
	envCmd.SetArgs([]string{"today", "--db", dbPath})
	if err := envCmd.Execute(); err != nil {
		t.Fatalf("today with NETLOG_FORMAT=json failed: %v", err)
	}
	var rep report.SummaryReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("expected JSON from NETLOG_FORMAT=json, got %q: %v", out.String(), err)
	}
}

func TestCLI_StatusExitCodeAndManPages(t *testing.T) {
	dbPath := seedTestDB(t)
	missingSock := filepath.Join(t.TempDir(), "missing.sock")

	var out bytes.Buffer
	statusCmd := NewRootCmd(time.Now, &out)
	statusCmd.SetArgs([]string{"status", "--db", dbPath, "--socket", missingSock, "-f", "json"})
	err := statusCmd.Execute()
	if err == nil || exitCodeFor(err) != exitDaemonUnavailable {
		t.Fatalf("expected exitDaemonUnavailable (3) for unreachable socket, got err=%v code=%d", err, exitCodeFor(err))
	}

	manDir := filepath.Join(t.TempDir(), "man")
	out.Reset()
	manCmd := NewRootCmd(time.Now, &out)
	manCmd.SetArgs([]string{"man", "--dir", manDir})
	if err := manCmd.Execute(); err != nil {
		t.Fatalf("man command failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(manDir, "netlog.1"))
	if err != nil {
		t.Fatalf("expected netlog.1 to be generated: %v", err)
	}
	if !strings.Contains(string(data), ".SH NAME") {
		t.Fatalf("expected roff .SH NAME in netlog.1, got %q", string(data))
	}
}

func TestLiveTUI_SparklineAndANSIPadding(t *testing.T) {
	if got := renderSparkline(nil, 5); got != "▁▁▁▁▁" {
		t.Fatalf("expected empty sparkline to pad with lowest block, got %q", got)
	}
	if got := renderSparkline([]uint64{0, 50, 100}, 4); got != "▁▁▄█" {
		t.Fatalf("unexpected sparkline: %q", got)
	}

	colored := "\033[36m▼ 1.00 MB/s\033[0m"
	if got := visibleLen(colored); got != 11 {
		t.Fatalf("expected visibleLen 11 for %q, got %d", colored, got)
	}
	fitted := fitVisible(colored, 15)
	if got := visibleLen(fitted); got != 15 {
		t.Fatalf("expected fitted visibleLen 15, got %d", got)
	}
}

func TestLiveTUI_FrameLayoutResponsiveAndNoPanic(t *testing.T) {
	tick := ipc.LiveTick{
		Timestamp: time.Date(2026, 12, 16, 10, 42, 15, 0, time.UTC),
		Samples: []ipc.LiveSample{
			{App: "firefox", Iface: "wlan0", RXBytes: 2 * 1024 * 1024, TXBytes: 100 * 1024},
			{App: "curl", Iface: "wlan0", RXBytes: 0, TXBytes: 0},
		},
	}

	sess := newLiveSession("wlan0", "wan", 0, false, false, false)
	sess.useColor = true
	sess.termSizeFn = func() (int, int) { return 110, 30 }

	var wide bytes.Buffer
	if err := sess.RenderTick(&wide, tick); err != nil {
		t.Fatalf("RenderTick wide: %v", err)
	}
	frame := wide.String()
	if !strings.HasPrefix(frame, "\033[H") || strings.Contains(frame, "\033[2J") {
		t.Fatalf("expected flicker-free \\033[H without \\033[2J")
	}
	plain := stripANSI(frame)
	for _, want := range []string{"netlog top", "SESSION & FILTERS", "ACTIVE APPLICATIONS (2)", "SESSION RX", "SESSION TX", "firefox"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("expected %q in wide frame:\n%s", want, plain)
		}
	}
	for _, ln := range strings.Split(strings.TrimSuffix(plain, "\n"), "\n") {
		if strings.HasPrefix(ln, "╭") || strings.HasPrefix(ln, "│") || strings.HasPrefix(ln, "╰") {
			if w := visibleLen(ln); w != 110 {
				t.Fatalf("expected boxed line width 110, got %d for %q", w, ln)
			}
		}
	}

	// Narrow layout (< 90 cols) hides SESSION RX/TX and uses compact top bar
	sess.termSizeFn = func() (int, int) { return 75, 20 }
	var narrow bytes.Buffer
	if err := sess.RenderTick(&narrow, tick); err != nil {
		t.Fatalf("RenderTick narrow: %v", err)
	}
	narrowPlain := stripANSI(narrow.String())
	if strings.Contains(narrowPlain, "SESSION & FILTERS") || strings.Contains(narrowPlain, "SESSION RX") {
		t.Fatalf("expected compact layout on 75-col terminal:\n%s", narrowPlain)
	}

	// Extremely small terminal (< 50 cols) must not panic
	sess.termSizeFn = func() (int, int) { return 35, 12 }
	var tiny bytes.Buffer
	if err := sess.RenderTick(&tiny, tick); err != nil {
		t.Fatalf("RenderTick tiny: %v", err)
	}
}

func TestLiveTUI_KeyboardShortcuts(t *testing.T) {
	sess := newLiveSession("wlan0", "wan", 0, false, false, false)
	sess.interactive = true
	sess.termSizeFn = func() (int, int) { return 110, 30 }

	tick := ipc.LiveTick{
		Timestamp: time.Date(2026, 12, 16, 10, 42, 15, 0, time.UTC),
		Samples: []ipc.LiveSample{
			{App: "firefox", Iface: "wlan0", Proto: "tcp", RXBytes: 2048, TXBytes: 512},
		},
	}

	var out bytes.Buffer
	if err := sess.RenderTick(&out, tick); err != nil {
		t.Fatalf("RenderTick: %v", err)
	}

	// Cycle sort: total -> rx -> tx -> name -> total
	sess.HandleKey('s', &out)
	if sess.sortBy != "rx" {
		t.Fatalf("expected sortBy=rx after 's', got %q", sess.sortBy)
	}
	// Cycle proto: all -> tcp -> udp
	sess.HandleKey('p', &out)
	if sess.proto != "tcp" {
		t.Fatalf("expected proto=tcp after 'p', got %q", sess.proto)
	}
	// Cycle scope: wan -> lan -> all
	sess.HandleKey('w', &out)
	if sess.scope != "lan" {
		t.Fatalf("expected scope=lan after 'w', got %q", sess.scope)
	}

	// Pause with Space: subsequent RenderTick must not increment sessionRX
	out.Reset()
	sess.HandleKey(' ', &out)
	if !sess.paused || !strings.Contains(stripANSI(out.String()), "[PAUSED]") {
		t.Fatalf("expected [PAUSED] state after Space")
	}
	prevSessRX := sess.sessionRX
	if err := sess.RenderTick(&out, tick); err != nil {
		t.Fatalf("RenderTick while paused: %v", err)
	}
	if sess.sessionRX != prevSessRX {
		t.Fatalf("expected sessionRX to remain %d while paused, got %d", prevSessRX, sess.sessionRX)
	}

	// Unpause and reset with 'r'
	sess.HandleKey(' ', &out)
	sess.HandleKey('r', &out)
	if sess.sessionRX != 0 || sess.peakTotal != 0 || len(sess.sessionByApp) != 0 {
		t.Fatalf("expected session counters to reset after 'r', got rx=%d peak=%d apps=%d",
			sess.sessionRX, sess.peakTotal, len(sess.sessionByApp))
	}

	// Quit keys
	for _, k := range []byte{'q', 'Q', 0x1b, 0x03} {
		if !sess.HandleKey(k, &out) {
			t.Fatalf("expected key %#x to trigger quit", k)
		}
	}
}

func TestCLI_SessionsAndTimeUnits(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "netlog.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	now := time.Now()
	hourTS := storage.HourBucket(now)
	sid1, err := store.EnsureBootSession(context.Background(), "test-boot-prev", now.Add(-5*time.Hour).Unix(), now.Add(-3*time.Hour).Unix())
	if err != nil {
		t.Fatalf("EnsureBootSession prev: %v", err)
	}
	sid2, err := store.EnsureBootSession(context.Background(), "test-boot-cur", now.Add(-1*time.Hour).Unix(), now.Unix())
	if err != nil {
		t.Fatalf("EnsureBootSession cur: %v", err)
	}
	if err := store.UpsertBatch(context.Background(), []storage.TrafficRecord{
		{HourTS: storage.HourBucket(now.Add(-4 * time.Hour)), SessionID: sid1, AppName: "curl", Iface: "wlan0", IsLAN: false, Proto: "tcp", RXBytes: 1000, TXBytes: 500},
		{HourTS: hourTS, SessionID: sid2, AppName: "firefox", Iface: "wlan0", IsLAN: false, Proto: "tcp", RXBytes: 4000, TXBytes: 1000},
	}); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}
	_ = store.Close()

	var out bytes.Buffer
	cmd := NewRootCmd(time.Now, &out)
	cmd.SetArgs([]string{"sessions", "--db", dbPath, "-f", "json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("sessions failed: %v", err)
	}
	var sessions []bootSessionSummary
	if err := json.Unmarshal(out.Bytes(), &sessions); err != nil {
		t.Fatalf("unmarshal sessions: %v", err)
	}
	if len(sessions) != 2 || sessions[0].TotalBytes != 5000 || sessions[1].TotalBytes != 1500 {
		t.Fatalf("unexpected boot sessions: %+v", sessions)
	}

	// Inspect previous session (-1)
	out.Reset()
	cmd = NewRootCmd(time.Now, &out)
	cmd.SetArgs([]string{"sessions", "--db", dbPath, "-f", "json", "-1"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("sessions -1 failed: %v", err)
	}
	var prevRep report.SummaryReport
	if err := json.Unmarshal(out.Bytes(), &prevRep); err != nil {
		t.Fatalf("unmarshal prevRep: %v", err)
	}
	if len(prevRep.Apps) != 1 || prevRep.Apps[0].App != "curl" {
		t.Fatalf("expected only curl in session -1, got %+v", prevRep.Apps)
	}

	// report --boot and --boot=-1
	out.Reset()
	cmd = NewRootCmd(time.Now, &out)
	cmd.SetArgs([]string{"report", "--db", dbPath, "--boot", "-f", "json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("report --boot failed: %v", err)
	}

	// report --by day --period week and today --by hour
	out.Reset()
	cmd = NewRootCmd(time.Now, &out)
	cmd.SetArgs([]string{"report", "--db", dbPath, "--period", "week", "--by", "day", "-c"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("report --period week --by day failed: %v", err)
	}
	out.Reset()
	cmd = NewRootCmd(time.Now, &out)
	cmd.SetArgs([]string{"today", "--db", dbPath, "--by", "hour", "-c"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("today --by hour failed: %v", err)
	}

	// Reject < 1h duration with exit code 2
	out.Reset()
	cmd = NewRootCmd(time.Now, &out)
	cmd.SetArgs([]string{"report", "--db", dbPath, "--last", "30m"})
	err = cmd.Execute()
	if err == nil || exitCodeFor(err) != exitUsage {
		t.Fatalf("expected exitUsage (2) for --last 30m, got err=%v code=%d", err, exitCodeFor(err))
	}

	// Reject conflicting flags with exit code 2
	out.Reset()
	cmd = NewRootCmd(time.Now, &out)
	cmd.SetArgs([]string{"report", "--db", dbPath, "--boot", "--days", "7"})
	err = cmd.Execute()
	if err == nil || exitCodeFor(err) != exitUsage {
		t.Fatalf("expected exitUsage (2) for --boot + --days, got err=%v code=%d", err, exitCodeFor(err))
	}

	out.Reset()
	cmd = NewRootCmd(time.Now, &out)
	cmd.SetArgs([]string{"app", "firefox", "--db", dbPath, "--by", "week", "--last", "2w", "-f", "json"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("app --by week --last 2w failed: %v", err)
	}
}

func TestCLI_NoShorthandFlagConflicts(t *testing.T) {
	root := NewRootCmd(time.Now, &bytes.Buffer{})
	pers := map[string]string{}
	root.PersistentFlags().VisitAll(func(f *pflag.Flag) {
		if f.Shorthand != "" {
			if prev, exists := pers[f.Shorthand]; exists {
				t.Fatalf("duplicate persistent shorthand -%s: %s and %s", f.Shorthand, prev, f.Name)
			}
			pers[f.Shorthand] = f.Name
		}
	})
	var checkCmd func(c *cobra.Command)
	checkCmd = func(c *cobra.Command) {
		seen := map[string]string{}
		for k, v := range pers {
			seen[k] = v
		}
		c.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Shorthand != "" {
				if prev, exists := seen[f.Shorthand]; exists && prev != f.Name {
					t.Fatalf("command %q shorthand -%s conflicts: %s vs %s", c.Name(), f.Shorthand, prev, f.Name)
				}
				seen[f.Shorthand] = f.Name
			}
		})
		for _, sub := range c.Commands() {
			checkCmd(sub)
		}
	}
	checkCmd(root)
}

func TestCLI_UnifiedShortcutsAndHiddenLegacy(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "netlog.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	now := time.Now()
	sid1, _ := store.EnsureBootSession(context.Background(), "b-prev", now.Add(-5*time.Hour).Unix(), now.Add(-3*time.Hour).Unix())
	sid2, _ := store.EnsureBootSession(context.Background(), "b-cur", now.Add(-1*time.Hour).Unix(), now.Unix())
	_ = store.UpsertBatch(context.Background(), []storage.TrafficRecord{
		{HourTS: storage.HourBucket(now.Add(-4 * time.Hour)), SessionID: sid1, AppName: "curl", Iface: "wlan0", Proto: "tcp", RXBytes: 1000, TXBytes: 500},
		{HourTS: storage.HourBucket(now), SessionID: sid2, AppName: "firefox", Iface: "wlan0", Proto: "udp", RXBytes: 4000, TXBytes: 1000},
	})
	_ = store.Close()

	// Short aliases & positional [when]
	for _, args := range [][]string{
		{"r", "--db", dbPath},
		{"r", "7d", "-c", "--db", dbPath},
		{"r", "month", "--by", "d", "--db", dbPath},
		{"r", "2026-W51", "--db", dbPath},
		{"r", "2026-12", "--db", dbPath},
		{"r", "hour", "--db", dbPath},
		{"r", "boot", "--db", dbPath},
		{"a", "firefox", "-b", "--db", dbPath},
		{"a", "firefox", "2w", "--by", "h", "--db", dbPath},
		{"b", "--db", dbPath},
		{"b", "-1", "-c", "-f", "json", "--db", dbPath},
		{"b", "-l", "--db", dbPath},
	} {
		var out bytes.Buffer
		cmd := NewRootCmd(time.Now, &out)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("command %v failed: %v", args, err)
		}
	}

	// Conflict between positional [when] and --boot/--from returns exitUsage (2)
	for _, badArgs := range [][]string{
		{"r", "7d", "--from", "today", "--db", dbPath},
		{"r", "7d", "-b", "--db", dbPath},
		{"b", "-l", "0", "--db", dbPath},
	} {
		var out bytes.Buffer
		cmd := NewRootCmd(time.Now, &out)
		cmd.SetArgs(badArgs)
		if err := cmd.Execute(); err == nil || exitCodeFor(err) != exitUsage {
			t.Fatalf("expected exitUsage (2) for %v, got err=%v", badArgs, err)
		}
	}

	// Hidden legacy flags must not appear in `netlog report --help`
	var helpBuf bytes.Buffer
	hCmd := NewRootCmd(time.Now, &helpBuf)
	hCmd.SetOut(&helpBuf)
	hCmd.SetArgs([]string{"report", "--help"})
	if err := hCmd.Execute(); err != nil {
		t.Fatalf("report --help: %v", err)
	}
	for _, hidden := range []string{"--last", "--period", "--days", "--month"} {
		if strings.Contains(helpBuf.String(), hidden) {
			t.Fatalf("expected legacy flag %s to be hidden from report --help", hidden)
		}
	}
}

func TestLiveSession_InteractiveUpgrades(t *testing.T) {
	sess := newLiveSession("", "all", 0, false, false, false)
	sess.interactive = true
	sess.termSizeFn = func() (int, int) { return 120, 30 }
	sess.SetBootBaseline(map[string]sessionAppTotals{
		"firefox": {rx: 10000, tx: 2000},
	}, 10000, 2000)

	tick := ipc.LiveTick{
		Timestamp: time.Now(),
		Samples: []ipc.LiveSample{
			{App: "firefox", Iface: "wlan0", Proto: "tcp", RXBytes: 2048, TXBytes: 512},
			{App: "curl", Iface: "eth0", Proto: "udp", RXBytes: 0, TXBytes: 0},
		},
	}
	var out bytes.Buffer
	if err := sess.RenderTick(&out, tick); err != nil {
		t.Fatalf("RenderTick: %v", err)
	}
	if !strings.Contains(stripANSI(out.String()), "PROTO") {
		t.Fatalf("expected PROTO column in top output")
	}

	// Live search '/' -> "fire" -> Enter
	out.Reset()
	sess.HandleKey('/', &out)
	for _, ch := range []byte("fire") {
		sess.HandleKey(ch, &out)
	}
	sess.HandleKey('\r', &out)
	if sess.filterText != "fire" || !strings.Contains(stripANSI(out.String()), "firefox") {
		t.Fatalf("expected filtered firefox, filter=%q", sess.filterText)
	}
	// Clear filter with Esc
	sess.HandleKey(0x1b, &out)
	if sess.filterText != "" {
		t.Fatalf("expected Esc to clear filter, got %q", sess.filterText)
	}

	// Toggle detail panel (Enter), Boot mode ('t'), Unit ('u'), HideIdle ('z'), Help ('?'), Iface ('i')
	sess.HandleKey('\r', &out)
	if !sess.showDetail || !strings.Contains(stripANSI(out.String()), "DETAILS:") {
		t.Fatalf("expected DETAILS panel after Enter")
	}
	sess.HandleKey('t', &out)
	if !sess.bootMode {
		t.Fatalf("expected bootMode=true after 't'")
	}
	sess.HandleKey('u', &out)
	if !sess.unitBits || !strings.Contains(stripANSI(out.String()), "bps") {
		t.Fatalf("expected bps unit after 'u'")
	}
	sess.HandleKey('z', &out)
	if !sess.hideIdle {
		t.Fatalf("expected hideIdle=true after 'z'")
	}
	sess.HandleKey('?', &out)
	if !sess.showHelp || !strings.Contains(stripANSI(out.String()), "KEYBOARD SHORTCUTS") {
		t.Fatalf("expected help panel after '?'")
	}
	sess.HandleKey('i', &out)
	if sess.iface == "" {
		t.Fatalf("expected iface to cycle to an observed interface after 'i'")
	}
}
