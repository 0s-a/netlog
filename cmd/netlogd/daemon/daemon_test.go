package netlogd

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/husam/netlog/internal/config"
	"github.com/husam/netlog/internal/storage"
)

type fakeSource struct {
	mu      sync.Mutex
	records []storage.TrafficRecord
	err     error
	flushed bool
}

func (f *fakeSource) Flush(now time.Time) ([]storage.TrafficRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.flushed = true
	return f.records, f.err
}

func (f *fakeSource) Close() error {
	return nil
}

type fakeSink struct {
	mu           sync.Mutex
	upserted     []storage.TrafficRecord
	pruneCutoffs []time.Time
	deletedCount int64
	pruneErr     error
	upsertErr    error
}

func (f *fakeSink) UpsertBatch(ctx context.Context, records []storage.TrafficRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.upserted = append(f.upserted, records...)
	return f.upsertErr
}

func (f *fakeSink) PruneOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pruneCutoffs = append(f.pruneCutoffs, cutoff)
	return f.deletedCount, f.pruneErr
}

func (f *fakeSink) Close() error {
	return nil
}

func TestDaemonFlushesOnGracefulShutdown(t *testing.T) {
	recs := []storage.TrafficRecord{
		{HourTS: time.Now().Unix(), AppName: "test-app", RXBytes: 100, TXBytes: 200},
	}
	src := &fakeSource{records: recs}
	sink := &fakeSink{}
	cfg := config.Config{
		Storage: config.StorageConfig{
			FlushIntervalSec: 3600,
			RetentionDays:    0,
		},
	}

	d := NewDaemon(src, sink, cfg, nil)
	d.now = func() time.Time { return time.Unix(1000, 0) }

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately to test graceful shutdown flush

	err := d.Run(ctx)
	if err != nil {
		t.Fatalf("unexpected run error: %v", err)
	}

	src.mu.Lock()
	if !src.flushed {
		t.Errorf("expected source to be flushed on shutdown")
	}
	src.mu.Unlock()

	sink.mu.Lock()
	defer sink.mu.Unlock()
	if len(sink.upserted) != 1 || sink.upserted[0].AppName != "test-app" {
		t.Errorf("expected upserted records to match, got %v", sink.upserted)
	}
}

func TestDaemonPrunesOnStartup(t *testing.T) {
	t.Run("prunes when retention days > 0", func(t *testing.T) {
		src := &fakeSource{}
		sink := &fakeSink{deletedCount: 5}
		cfg := config.Config{
			Storage: config.StorageConfig{
				FlushIntervalSec: 60,
				RetentionDays:    180,
			},
		}

		d := NewDaemon(src, sink, cfg, nil)
		fixedNow := time.Unix(1700000000, 0)
		d.now = func() time.Time { return fixedNow }

		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()

		_ = d.Run(ctx)

		sink.mu.Lock()
		defer sink.mu.Unlock()
		if len(sink.pruneCutoffs) == 0 {
			t.Fatalf("expected PruneOlderThan to be called on startup")
		}
		expectedCutoff := fixedNow.Add(-180 * 24 * time.Hour)
		if !sink.pruneCutoffs[0].Equal(expectedCutoff) {
			t.Errorf("expected cutoff %v, got %v", expectedCutoff, sink.pruneCutoffs[0])
		}
	})

	t.Run("does not prune when retention days <= 0", func(t *testing.T) {
		src := &fakeSource{}
		sink := &fakeSink{}
		cfg := config.Config{
			Storage: config.StorageConfig{
				FlushIntervalSec: 60,
				RetentionDays:    0,
			},
		}

		d := NewDaemon(src, sink, cfg, nil)

		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()

		_ = d.Run(ctx)

		sink.mu.Lock()
		defer sink.mu.Unlock()
		if len(sink.pruneCutoffs) > 0 {
			t.Errorf("expected PruneOlderThan not to be called, got cutoffs: %v", sink.pruneCutoffs)
		}
	})
}
