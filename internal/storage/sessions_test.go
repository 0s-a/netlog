package storage_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/husam/netlog/internal/storage"
	_ "modernc.org/sqlite"
)

func TestBootSessionsLifecycleAndPrune(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "netlog.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	oldBoot := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	curBoot := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)

	oldID, err := store.EnsureBootSession(ctx, "boot-old", oldBoot.Unix(), oldBoot.Add(2*time.Hour).Unix())
	if err != nil {
		t.Fatalf("EnsureBootSession old: %v", err)
	}
	curID1, err := store.EnsureBootSession(ctx, "boot-cur", curBoot.Unix(), curBoot.Add(30*time.Minute).Unix())
	if err != nil {
		t.Fatalf("EnsureBootSession cur: %v", err)
	}
	curID2, err := store.EnsureBootSession(ctx, "boot-cur", curBoot.Unix(), curBoot.Add(time.Hour).Unix())
	if err != nil {
		t.Fatalf("EnsureBootSession cur reuse: %v", err)
	}
	if curID1 != curID2 {
		t.Fatalf("expected same session ID on restart within same boot, got %d vs %d", curID1, curID2)
	}
	if err := store.UpdateBootSessionEnd(ctx, curID1, curBoot.Add(2*time.Hour).Unix()); err != nil {
		t.Fatalf("UpdateBootSessionEnd: %v", err)
	}

	if err := store.UpsertBatch(ctx, []storage.TrafficRecord{
		{HourTS: storage.HourBucket(oldBoot), SessionID: oldID, AppName: "curl", Iface: "eth0", Proto: "tcp", RXBytes: 100, TXBytes: 50},
		{HourTS: storage.HourBucket(curBoot), SessionID: curID1, AppName: "firefox", Iface: "wlan0", Proto: "tcp", RXBytes: 2000, TXBytes: 500},
	}); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}

	sessions, err := store.ListBootSessions(ctx, 0)
	if err != nil {
		t.Fatalf("ListBootSessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(sessions))
	}
	if sessions[0].BootID != "boot-cur" || sessions[0].TotalBytes != 2500 {
		t.Fatalf("unexpected newest session: %+v", sessions[0])
	}

	prev, err := store.ResolveBootSessionByOffset(ctx, -1)
	if err != nil || prev.ID != oldID {
		t.Fatalf("ResolveBootSessionByOffset(-1): got %+v, err=%v", prev, err)
	}

	// Pruning older than 2026-06-01 removes old hourly rows and boot-old, while keeping active curID1.
	if _, err := store.PruneOlderThanWithActive(ctx, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), curID1); err != nil {
		t.Fatalf("PruneOlderThanWithActive: %v", err)
	}
	sessions, err = store.ListBootSessions(ctx, 0)
	if err != nil {
		t.Fatalf("ListBootSessions after prune: %v", err)
	}
	if len(sessions) != 1 || sessions[0].BootID != "boot-cur" {
		t.Fatalf("expected only boot-cur after prune, got %+v", sessions)
	}
}

func TestMigrationV6ToV7PreservesExistingData(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "v6.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	// Seed minimal v6 schema + data
	_, err = rawDB.Exec(`
		CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at INTEGER NOT NULL);
		INSERT INTO schema_migrations (version, applied_at) VALUES (6, 1700000000);
		CREATE TABLE traffic_hourly (
			hour_ts INTEGER NOT NULL,
			app_name TEXT NOT NULL,
			iface TEXT NOT NULL DEFAULT 'unknown',
			is_lan INTEGER NOT NULL DEFAULT 0 CHECK (is_lan IN (0, 1)),
			proto TEXT NOT NULL DEFAULT 'unknown',
			rx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
			tx_bytes INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
			PRIMARY KEY (hour_ts, app_name, iface, is_lan, proto)
		) WITHOUT ROWID;
		INSERT INTO traffic_hourly (hour_ts, app_name, iface, is_lan, proto, rx_bytes, tx_bytes)
		VALUES (1700000400, 'firefox', 'wlan0', 0, 'tcp', 12345, 6789);
	`)
	if err != nil {
		rawDB.Close()
		t.Fatalf("seed v6 schema: %v", err)
	}
	rawDB.Close()

	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite migrate v6->v7: %v", err)
	}
	defer store.Close()

	ver, err := store.SchemaVersion(context.Background())
	if err != nil || ver != 7 {
		t.Fatalf("expected schema version 7, got %d (err=%v)", ver, err)
	}

	var sid int64
	var rx, tx uint64
	if err := store.DB().QueryRow(`SELECT session_id, rx_bytes, tx_bytes FROM traffic_hourly WHERE app_name = 'firefox'`).Scan(&sid, &rx, &tx); err != nil {
		t.Fatalf("query migrated row: %v", err)
	}
	if sid != 0 || rx != 12345 || tx != 6789 {
		t.Fatalf("unexpected migrated row: session_id=%d rx=%d tx=%d", sid, rx, tx)
	}
}
