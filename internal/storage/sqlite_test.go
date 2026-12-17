package storage_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/husam/netlog/internal/storage"
)

func TestOpenWriteAppliesWALAndMigrations(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "nested", "netlog.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	defer store.Close()

	mode, err := store.JournalMode(context.Background())
	if err != nil {
		t.Fatalf("JournalMode: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("expected journal_mode=wal, got %q", mode)
	}

	ver, err := store.SchemaVersion(context.Background())
	if err != nil {
		t.Fatalf("SchemaVersion: %v", err)
	}
	if ver < 1 {
		t.Fatalf("expected schema version >= 1, got %d", ver)
	}

	// Re-opening must be idempotent.
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store2, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("re-open OpenWrite: %v", err)
	}
	defer store2.Close()
}

func TestUpsertBatchAccumulatesBytes(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "netlog.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	defer store.Close()

	hour := storage.HourBucket(time.Date(2026, 12, 8, 3, 45, 0, 0, time.UTC))

	err = store.UpsertBatch(ctx, []storage.TrafficRecord{
		{HourTS: hour, AppName: "firefox", RXBytes: 1000, TXBytes: 200},
		{HourTS: hour, AppName: "curl", RXBytes: 500, TXBytes: 100},
		{HourTS: hour, AppName: "empty", RXBytes: 0, TXBytes: 0},
	})
	if err != nil {
		t.Fatalf("UpsertBatch 1: %v", err)
	}

	err = store.UpsertBatch(ctx, []storage.TrafficRecord{
		{HourTS: hour, AppName: "firefox", RXBytes: 2500, TXBytes: 300},
	})
	if err != nil {
		t.Fatalf("UpsertBatch 2: %v", err)
	}

	var rx, tx uint64
	err = store.DB().QueryRowContext(ctx,
		`SELECT rx_bytes, tx_bytes FROM traffic_hourly WHERE hour_ts = ? AND app_name = ?`,
		hour, "firefox",
	).Scan(&rx, &tx)
	if err != nil {
		t.Fatalf("query firefox: %v", err)
	}
	if rx != 3500 || tx != 500 {
		t.Fatalf("expected accumulated (3500, 500), got (%d, %d)", rx, tx)
	}

	var count int
	if err := store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM traffic_hourly WHERE app_name = 'empty'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("expected zero-byte record to be skipped, got count=%d", count)
	}
}

func TestPruneOlderThan(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "netlog.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	oldHour := storage.HourBucket(now.Add(-200 * 24 * time.Hour))
	recentHour := storage.HourBucket(now.Add(-10 * 24 * time.Hour))

	if err := store.UpsertBatch(ctx, []storage.TrafficRecord{
		{HourTS: oldHour, AppName: "oldapp", RXBytes: 100, TXBytes: 50},
		{HourTS: recentHour, AppName: "newapp", RXBytes: 200, TXBytes: 80},
	}); err != nil {
		t.Fatal(err)
	}

	cutoff := now.Add(-180 * 24 * time.Hour)
	deleted, err := store.PruneOlderThan(ctx, cutoff)
	if err != nil {
		t.Fatalf("PruneOlderThan: %v", err)
	}
	if deleted != 2 {
		t.Fatalf("expected 2 deleted rows (hourly + daily), got %d", deleted)
	}

	var remaining int
	if err := store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM traffic_hourly`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatalf("expected 1 remaining row, got %d", remaining)
	}
}

func TestConcurrentWALReadDuringWrites(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "netlog.db")
	writer, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	defer writer.Close()

	reader, err := storage.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnly: %v", err)
	}
	defer reader.Close()

	// Ensure OpenReadOnly enforces query_only.
	if _, err := reader.DB().ExecContext(ctx, `INSERT INTO traffic_hourly(hour_ts, app_name, rx_bytes, tx_bytes) VALUES (1, 'x', 1, 1)`); err == nil {
		t.Fatalf("expected write via OpenReadOnly to fail")
	}

	hour := storage.HourBucket(time.Now())
	var wg sync.WaitGroup
	errCh := make(chan error, 2)

	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			if err := writer.UpsertBatch(ctx, []storage.TrafficRecord{
				{HourTS: hour, AppName: "wget", RXBytes: 1024, TXBytes: 128},
			}); err != nil {
				errCh <- err
				return
			}
		}
	}()

	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			var total uint64
			row := reader.DB().QueryRowContext(ctx, `SELECT COALESCE(SUM(rx_bytes), 0) FROM traffic_hourly`)
			if err := row.Scan(&total); err != nil {
				errCh <- err
				return
			}
		}
	}()

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent WAL error: %v", err)
	}
}

func TestUpsertBatch_SeparatesLANAndWAN(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "netlog.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	ver, err := store.SchemaVersion(ctx)
	if err != nil {
		t.Fatalf("SchemaVersion: %v", err)
	}
	if ver != 6 {
		t.Fatalf("expected schema version 6, got %d", ver)
	}

	hour := storage.HourBucket(time.Now().UTC())
	err = store.UpsertBatch(ctx, []storage.TrafficRecord{
		{HourTS: hour, AppName: "rsync", Iface: "eth0", IsLAN: false, Proto: "tcp", RXBytes: 100, TXBytes: 50},
		{HourTS: hour, AppName: "rsync", Iface: "eth0", IsLAN: true, Proto: "tcp", RXBytes: 5000, TXBytes: 2500},
		{HourTS: hour, AppName: "rsync", Iface: "eth0", IsLAN: false, Proto: "udp", RXBytes: 300, TXBytes: 100},
	})
	if err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}

	var count int
	if err := store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM traffic_hourly WHERE app_name = 'rsync'`).Scan(&count); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if count != 3 {
		t.Fatalf("expected 3 separate rows (WAN tcp, LAN tcp, WAN udp), got %d", count)
	}
}
