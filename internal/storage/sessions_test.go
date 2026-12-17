package storage_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/husam/netlog/internal/storage"
)

func TestBootSessionsLifecycle(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "netlog.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		t.Fatalf("OpenWrite: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	oldBoot := time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)
	curBoot := time.Date(2026, 12, 17, 4, 0, 0, 0, time.UTC)

	if err := store.UpsertBootSession(ctx, "boot-old", oldBoot.Unix(), oldBoot.Add(2*time.Hour).Unix()); err != nil {
		t.Fatalf("UpsertBootSession old: %v", err)
	}
	if err := store.UpsertBootSession(ctx, "boot-cur", curBoot.Unix(), curBoot.Add(30*time.Minute).Unix()); err != nil {
		t.Fatalf("UpsertBootSession cur: %v", err)
	}
	if err := store.UpsertBootSession(ctx, "boot-cur", curBoot.Unix(), curBoot.Add(time.Hour).Unix()); err != nil {
		t.Fatalf("UpsertBootSession cur update: %v", err)
	}

	sessions, err := store.ListBootSessions(ctx, 0)
	if err != nil {
		t.Fatalf("ListBootSessions: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(sessions))
	}
	if sessions[0].BootID != "boot-cur" || sessions[0].LastSeenTS != curBoot.Add(time.Hour).Unix() {
		t.Fatalf("unexpected newest session: %+v", sessions[0])
	}

	// Pruning older than 2026-06-01 removes boot-old but keeps boot-cur.
	if _, err := store.PruneOlderThan(ctx, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("PruneOlderThan: %v", err)
	}
	sessions, err = store.ListBootSessions(ctx, 0)
	if err != nil {
		t.Fatalf("ListBootSessions after prune: %v", err)
	}
	if len(sessions) != 1 || sessions[0].BootID != "boot-cur" {
		t.Fatalf("expected only boot-cur after prune, got %+v", sessions)
	}
}
