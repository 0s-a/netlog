package collector_test

import (
	"testing"
	"time"

	"github.com/husam/netlog/internal/collector"
)

func TestAggregateEntries(t *testing.T) {
	now := time.Date(2026, 12, 8, 3, 30, 0, 0, time.UTC)
	resolver := collector.NewProcResolverWithReader(64, time.Minute, func() time.Time { return now }, func(path string) (string, error) {
		if path == "/proc/10/exe" || path == "/proc/11/exe" {
			return "/usr/lib/firefox/firefox", nil
		}
		return "", nil
	})

	excluded := map[string]struct{}{"sshd": {}}
	entries := []collector.RawEntry{
		{Tgid: 10, Comm: "firefox", RXBytes: 1000, TXBytes: 100},
		{Tgid: 11, Comm: "Isolated Web Co", RXBytes: 500, TXBytes: 50},
		{Tgid: 12, Comm: "curl", RXBytes: 256, TXBytes: 64},
		{Tgid: 13, Comm: "sshd", RXBytes: 9999, TXBytes: 9999},
		{Tgid: 14, Comm: "idle", RXBytes: 0, TXBytes: 0},
	}

	records := collector.AggregateEntries(entries, now, resolver, excluded)
	if len(records) != 2 {
		t.Fatalf("expected 2 aggregated records (firefox, curl), got %d: %+v", len(records), records)
	}

	byApp := make(map[string]struct{ rx, tx uint64 })
	for _, r := range records {
		byApp[r.AppName] = struct{ rx, tx uint64 }{r.RXBytes, r.TXBytes}
	}

	if got := byApp["firefox"]; got.rx != 1500 || got.tx != 150 {
		t.Fatalf("expected firefox (1500, 150), got %+v", got)
	}
	if got := byApp["curl"]; got.rx != 256 || got.tx != 64 {
		t.Fatalf("expected curl (256, 64), got %+v", got)
	}
}
