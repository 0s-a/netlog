package collector_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/husam/netlog/internal/collector"
)

func TestProcResolver_ExeAndFallback(t *testing.T) {
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	r := collector.NewProcResolverWithReader(128, time.Minute, func() time.Time { return now }, func(path string) (string, error) {
		switch path {
		case "/proc/100/exe":
			return "/usr/lib/firefox/firefox", nil
		case "/proc/101/exe":
			return "/usr/bin/transmission-gtk (deleted)", nil
		default:
			return "", errors.New("enoent")
		}
	})

	if got := r.Resolve(100, "Isolated Web Co"); got != "firefox" {
		t.Fatalf("expected firefox, got %q", got)
	}
	if got := r.Resolve(101, "transmission-gt"); got != "transmission-gtk" {
		t.Fatalf("expected transmission-gtk, got %q", got)
	}
	// Ephemeral process exited -> fallback to kernel comm.
	if got := r.Resolve(999, "curl"); got != "curl" {
		t.Fatalf("expected fallback comm curl, got %q", got)
	}
	// Kernel/unknown tgid=0 -> comm.
	if got := r.Resolve(0, "kworker"); got != "kworker" {
		t.Fatalf("expected kworker, got %q", got)
	}
}

func TestProcResolver_CacheTTLExpiration(t *testing.T) {
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	calls := 0
	r := collector.NewProcResolverWithReader(128, time.Minute, func() time.Time { return now }, func(path string) (string, error) {
		calls++
		if calls == 1 {
			return "/usr/bin/app1", nil
		}
		return "/usr/bin/app2", nil
	})

	if got := r.Resolve(42, "app1"); got != "app1" {
		t.Fatalf("expected app1, got %q", got)
	}
	// Cached within TTL.
	if got := r.Resolve(42, "app1"); got != "app1" || calls != 1 {
		t.Fatalf("expected cached app1 with 1 call, got %q (calls=%d)", got, calls)
	}
	// Advance past TTL (simulating PID reuse with expired cache).
	now = now.Add(2 * time.Minute)
	if got := r.Resolve(42, "app2"); got != "app2" || calls != 2 {
		t.Fatalf("expected refreshed app2 after TTL, got %q (calls=%d)", got, calls)
	}
}

func TestProcResolver_TgidReuseDifferentComm(t *testing.T) {
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	exe := "/usr/bin/curl"
	calls := 0
	r := collector.NewProcResolverWithReader(128, 5*time.Minute, func() time.Time { return now }, func(path string) (string, error) {
		calls++
		return exe, nil
	})

	if got := r.Resolve(77, "curl"); got != "curl" {
		t.Fatalf("expected curl, got %q", got)
	}
	// Within TTL, same tgid is reused by a different process with a different comm.
	exe = "/usr/bin/wget"
	if got := r.Resolve(77, "wget"); got != "wget" {
		t.Fatalf("expected wget on tgid reuse within TTL, got %q", got)
	}
	if calls != 2 {
		t.Fatalf("expected 2 readlink calls, got %d", calls)
	}
}

func TestProcResolver_LiveSelfExe(t *testing.T) {
	r := collector.NewProcResolver()
	selfExe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		t.Skipf("cannot read /proc/self/exe: %v", err)
	}
	want := filepath.Base(selfExe)
	got := r.Resolve(uint32(os.Getpid()), "fallback")
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestProcResolver_AppGrouping(t *testing.T) {
	// Non-existent tgid forces fallback to comm while exercising normalizeAppName.
	const missingTGID = ^uint32(0) - 1

	// Default grouping enabled
	rDefault := collector.NewProcResolverWithConfig(true, nil)
	if got := rDefault.Resolve(missingTGID, "Isolated Web Co"); got != "firefox" {
		t.Fatalf("expected firefox for Isolated Web Co, got %q", got)
	}
	if got := rDefault.Resolve(missingTGID-1, "chrome_crashpad"); got != "chrome" {
		t.Fatalf("expected chrome for chrome_crashpad, got %q", got)
	}

	// Custom prefix rules sorted deterministically (longest prefix wins)
	rCustom := collector.NewProcResolverWithConfig(true, map[string]string{
		"code*":        "vscode",
		"code-helper*": "vscode-helper",
		"Web Content":  "my-browser",
	})
	if got := rCustom.Resolve(missingTGID-2, "code-helper-gpu"); got != "vscode-helper" {
		t.Fatalf("expected longest prefix match vscode-helper, got %q", got)
	}
	if got := rCustom.Resolve(missingTGID-3, "code-insiders"); got != "vscode" {
		t.Fatalf("expected prefix match vscode, got %q", got)
	}
	if got := rCustom.Resolve(missingTGID-4, "Web Content"); got != "my-browser" {
		t.Fatalf("expected custom override my-browser, got %q", got)
	}

	// Grouping disabled
	rDisabled := collector.NewProcResolverWithConfig(false, map[string]string{
		"code*": "vscode",
	})
	if got := rDisabled.Resolve(missingTGID-5, "Isolated Web Co"); got != "Isolated Web Co" {
		t.Fatalf("expected ungrouped name when group_apps=false, got %q", got)
	}
	if got := rDisabled.Resolve(missingTGID-6, "code-insiders"); got != "code-insiders" {
		t.Fatalf("expected ungrouped name when group_apps=false, got %q", got)
	}
}
