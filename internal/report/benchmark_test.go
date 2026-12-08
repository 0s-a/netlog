package report

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/husam/netlog/internal/storage"
)

func seedYearlyDB(tb testing.TB) (string, time.Time) {
	dbPath := filepath.Join(tb.TempDir(), "bench.db")
	store, err := storage.OpenWrite(dbPath)
	if err != nil {
		tb.Fatalf("failed to open write store: %v", err)
	}
	defer store.Close()

	ctx := context.Background()
	now := time.Now().UTC()
	startHour := time.Date(now.Year()-1, now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	// 50 apps across 8760 hourly buckets = 438,000 records
	apps := make([]string, 50)
	for i := 0; i < 50; i++ {
		apps[i] = fmt.Sprintf("app-%02d", i)
	}

	batch := make([]storage.TrafficRecord, 0, 10000)
	for h := 0; h < 8760; h++ {
		t := startHour.Add(time.Duration(h) * time.Hour)
		hourTs := storage.HourBucket(t)
		for _, app := range apps {
			batch = append(batch, storage.TrafficRecord{
				HourTS:  hourTs,
				AppName: app,
				RXBytes: 1024,
				TXBytes: 2048,
			})
			if len(batch) >= 10000 {
				if err := store.UpsertBatch(ctx, batch); err != nil {
					tb.Fatalf("failed to upsert batch: %v", err)
				}
				batch = batch[:0]
			}
		}
	}
	if len(batch) > 0 {
		if err := store.UpsertBatch(ctx, batch); err != nil {
			tb.Fatalf("failed to upsert final batch: %v", err)
		}
	}

	return dbPath, now
}

func BenchmarkQuerySummary365Days(b *testing.B) {
	dbPath, now := seedYearlyDB(b)
	store, err := storage.OpenReadOnly(dbPath)
	if err != nil {
		b.Fatalf("failed to open read-only store: %v", err)
	}
	defer store.Close()

	p, err := DaysPeriod(now, 365)
	if err != nil {
		b.Fatalf("failed to create period: %v", err)
	}

	ctx := context.Background()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := QuerySummary(ctx, store.DB(), p, 0)
		if err != nil {
			b.Fatalf("query summary failed: %v", err)
		}
	}
}

func TestQuerySummary365DaysLatencyUnder200ms(t *testing.T) {
	dbPath, now := seedYearlyDB(t)
	store, err := storage.OpenReadOnly(dbPath)
	if err != nil {
		t.Fatalf("failed to open read-only store: %v", err)
	}
	defer store.Close()

	p, err := DaysPeriod(now, 365)
	if err != nil {
		t.Fatalf("failed to create period: %v", err)
	}

	ctx := context.Background()
	start := time.Now()
	rep, err := QuerySummary(ctx, store.DB(), p, 0)
	if err != nil {
		t.Fatalf("query summary failed: %v", err)
	}

	err = WriteSummary(io.Discard, rep, "table", false)
	if err != nil {
		t.Fatalf("write summary failed: %v", err)
	}

	elapsed := time.Since(start)
	t.Logf("Elapsed time for 365-day query and write: %v", elapsed)

	if len(rep.Apps) != 50 {
		t.Errorf("expected 50 apps, got %d", len(rep.Apps))
	}
	if elapsed >= 200*time.Millisecond {
		t.Errorf("latency %v exceeded 200ms target", elapsed)
	}
}
