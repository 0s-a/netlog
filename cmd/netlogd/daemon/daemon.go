package netlogd

import (
	"context"
	"log/slog"
	"time"

	"github.com/husam/netlog/internal/config"
	"github.com/husam/netlog/internal/storage"
)

// TrafficSource defines the interface for draining traffic statistics.
type TrafficSource interface {
	Flush(now time.Time) ([]storage.TrafficRecord, error)
	Close() error
}

// TrafficSink defines the interface for persisting and pruning traffic records.
type TrafficSink interface {
	UpsertBatch(ctx context.Context, records []storage.TrafficRecord) error
	PruneOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
	Close() error
}

// Daemon coordinates periodic flushing of eBPF traffic stats and daily retention pruning.
type Daemon struct {
	src           TrafficSource
	sink          TrafficSink
	flushInterval time.Duration
	retentionDays int
	now           func() time.Time
	logger        *slog.Logger
}

// NewDaemon initializes a Daemon instance with configuration parameters.
func NewDaemon(src TrafficSource, sink TrafficSink, cfg config.Config, logger *slog.Logger) *Daemon {
	if logger == nil {
		logger = slog.Default()
	}
	flushInterval := time.Duration(cfg.Storage.FlushIntervalSec) * time.Second
	if flushInterval <= 0 {
		flushInterval = 60 * time.Second
	}
	return &Daemon{
		src:           src,
		sink:          sink,
		flushInterval: flushInterval,
		retentionDays: cfg.Storage.RetentionDays,
		now:           time.Now,
		logger:        logger,
	}
}

// Run starts the daemon event loops, performs initial pruning, and runs until context cancellation.
func (d *Daemon) Run(ctx context.Context) error {
	d.pruneOnce(ctx)

	flushTicker := time.NewTicker(d.flushInterval)
	defer flushTicker.Stop()

	pruneTicker := time.NewTicker(24 * time.Hour)
	defer pruneTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return d.flushOnce(shutdownCtx)
		case <-flushTicker.C:
			if err := d.flushOnce(ctx); err != nil {
				d.logger.Error("flush failed", "err", err)
			}
		case <-pruneTicker.C:
			d.pruneOnce(ctx)
		}
	}
}

func (d *Daemon) flushOnce(ctx context.Context) error {
	records, err := d.src.Flush(d.now())
	if err != nil {
		return err
	}
	if len(records) == 0 {
		return nil
	}
	return d.sink.UpsertBatch(ctx, records)
}

func (d *Daemon) pruneOnce(ctx context.Context) {
	if d.retentionDays <= 0 {
		return
	}
	cutoff := d.now().Add(-time.Duration(d.retentionDays) * 24 * time.Hour)
	deleted, err := d.sink.PruneOlderThan(ctx, cutoff)
	if err != nil {
		d.logger.Error("prune failed", "err", err)
	} else if deleted > 0 {
		d.logger.Info("pruned old records", "deleted", deleted)
	}
}
