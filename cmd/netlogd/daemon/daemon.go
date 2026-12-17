package netlogd

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/husam/netlog/internal/collector"
	"github.com/husam/netlog/internal/config"
	"github.com/husam/netlog/internal/ipc"
	"github.com/husam/netlog/internal/storage"
	"golang.org/x/sys/unix"
)

// TrafficSource defines the interface for draining traffic statistics.
type TrafficSource interface {
	Flush(now time.Time) ([]storage.TrafficRecord, error)
	Close() error
}

// DiagProvider is optionally implemented by TrafficSource to expose in-kernel diagnostic counters.
type DiagProvider interface {
	DiagStats() (collector.DiagStats, error)
}

// TrafficSink defines the interface for persisting and pruning traffic records.
type TrafficSink interface {
	UpsertBatch(ctx context.Context, records []storage.TrafficRecord) error
	PruneOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
	Close() error
}

// BootSessionManager is optionally implemented by TrafficSink to record device boot sessions.
type BootSessionManager interface {
	EnsureBootSession(ctx context.Context, bootID string, startedAt, now int64) (int64, error)
	UpdateBootSessionEnd(ctx context.Context, sessionID, endedAt int64) error
}

// ActiveSessionPruner is optionally implemented by TrafficSink to exclude the active boot session from pruning.
type ActiveSessionPruner interface {
	PruneOlderThanWithActive(ctx context.Context, cutoff time.Time, activeSessionIDs ...int64) (int64, error)
}

const maxPendingEntries = 8192

type pendingKey struct {
	hourTS    int64
	sessionID int64
	app       string
	iface     string
	isLAN     bool
	proto     string
}

// Daemon coordinates periodic flushing of eBPF traffic stats, lazy live streaming, and daily retention pruning.
type Daemon struct {
	src           TrafficSource
	sink          TrafficSink
	flushInterval time.Duration
	retentionDays int
	now           func() time.Time
	startedAt     time.Time
	logger        *slog.Logger

	mu            sync.Mutex
	sessionID     int64
	pending       map[pendingKey]storage.TrafficRecord
	lastFlushAt   *time.Time
	liveClientsCh chan int
	liveBroadcast func(ipc.LiveTick)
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
	nowFn := time.Now
	return &Daemon{
		src:           src,
		sink:          sink,
		flushInterval: flushInterval,
		retentionDays: cfg.Storage.RetentionDays,
		now:           nowFn,
		startedAt:     nowFn(),
		logger:        logger,
		pending:       make(map[pendingKey]storage.TrafficRecord),
		liveClientsCh: make(chan int, 16),
	}
}

// SetLiveBroadcaster registers a callback invoked with 1-second live traffic snapshots.
func (d *Daemon) SetLiveBroadcaster(fn func(ipc.LiveTick)) {
	d.mu.Lock()
	d.liveBroadcast = fn
	d.mu.Unlock()
}

// NotifyLiveClients informs the daemon loop when the number of connected /live clients changes.
func (d *Daemon) NotifyLiveClients(count int) {
	select {
	case d.liveClientsCh <- count:
	default:
		// Drain stale notification if full and push latest count.
		select {
		case <-d.liveClientsCh:
		default:
		}
		select {
		case d.liveClientsCh <- count:
		default:
		}
	}
}

// Status returns a snapshot of daemon health and eBPF drop counters for IPC /status queries.
func (d *Daemon) Status() ipc.StatusResponse {
	d.mu.Lock()
	var lastFlush *time.Time
	if d.lastFlushAt != nil {
		t := *d.lastFlushAt
		lastFlush = &t
	}
	d.mu.Unlock()

	var drops uint64
	if dp, ok := d.src.(DiagProvider); ok {
		if ds, err := dp.DiagStats(); err == nil {
			drops = ds.MapFullDrops
		}
	}

	return ipc.StatusResponse{
		Running:      true,
		PID:          os.Getpid(),
		UptimeSec:    int64(d.now().Sub(d.startedAt).Seconds()),
		LastFlushAt:  lastFlush,
		MapFullDrops: drops,
	}
}

// Run starts the daemon event loops, performs initial pruning, and runs until context cancellation.
func (d *Daemon) Run(ctx context.Context) error {
	d.pruneOnce(ctx)

	flushTicker := time.NewTicker(d.flushInterval)
	defer flushTicker.Stop()

	d.initBootSession(ctx, d.now())

	pruneTicker := time.NewTicker(24 * time.Hour)
	defer pruneTicker.Stop()

	liveTicker := time.NewTicker(time.Second)
	liveTicker.Stop()
	defer liveTicker.Stop()
	liveActive := false

	for {
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return d.flushOnce(shutdownCtx)
		case count := <-d.liveClientsCh:
			if count > 0 && !liveActive {
				liveTicker.Reset(time.Second)
				liveActive = true
			} else if count <= 0 && liveActive {
				liveTicker.Stop()
				liveActive = false
			}
		case <-liveTicker.C:
			if err := d.sampleLive(); err != nil {
				d.logger.Error("live sample failed", "err", err)
			}
		case <-flushTicker.C:
			if err := d.flushOnce(ctx); err != nil {
				d.logger.Error("flush failed", "err", err)
			}
		case <-pruneTicker.C:
			d.pruneOnce(ctx)
		}
	}
}

func (d *Daemon) sampleLive() error {
	now := d.now()
	records, err := d.src.Flush(now)
	if err != nil {
		return err
	}

	samples := make([]ipc.LiveSample, 0, len(records))
	d.mu.Lock()
	d.accumulatePendingLocked(records)
	for _, r := range records {
		if r.RXBytes == 0 && r.TXBytes == 0 {
			continue
		}
		samples = append(samples, ipc.LiveSample{
			App:     r.AppName,
			Iface:   r.Iface,
			IsLAN:   r.IsLAN,
			Proto:   r.Proto,
			RXBytes: r.RXBytes,
			TXBytes: r.TXBytes,
		})
	}
	bc := d.liveBroadcast
	d.mu.Unlock()

	if bc != nil {
		bc(ipc.LiveTick{
			Timestamp: now,
			Samples:   samples,
		})
	}
	return nil
}

func (d *Daemon) accumulatePendingLocked(records []storage.TrafficRecord) {
	warned := false
	sid := d.sessionID
	for _, r := range records {
		if r.RXBytes == 0 && r.TXBytes == 0 {
			continue
		}
		recSID := r.SessionID
		if recSID == 0 {
			recSID = sid
		}
		k := pendingKey{hourTS: r.HourTS, sessionID: recSID, app: r.AppName, iface: r.Iface, isLAN: r.IsLAN, proto: r.Proto}
		acc, exists := d.pending[k]
		if !exists && len(d.pending) >= maxPendingEntries {
			if !warned {
				d.logger.Warn("pending buffer cap reached; evicting oldest entry", "cap", maxPendingEntries)
				warned = true
			}
			d.evictOldestPendingLocked()
		}
		acc.HourTS = r.HourTS
		acc.SessionID = recSID
		acc.AppName = r.AppName
		acc.Iface = r.Iface
		acc.IsLAN = r.IsLAN
		acc.Proto = r.Proto
		acc.RXBytes += r.RXBytes
		acc.TXBytes += r.TXBytes
		d.pending[k] = acc
	}
}

func (d *Daemon) evictOldestPendingLocked() {
	var oldestKey pendingKey
	first := true
	for k := range d.pending {
		if first || k.hourTS < oldestKey.hourTS {
			oldestKey = k
			first = false
		}
	}
	if !first {
		delete(d.pending, oldestKey)
	}
}

func (d *Daemon) flushOnce(ctx context.Context) error {
	now := d.now()
	records, err := d.src.Flush(now)
	if err != nil {
		return err
	}

	d.mu.Lock()
	d.accumulatePendingLocked(records)
	merged := make([]storage.TrafficRecord, 0, len(d.pending))
	for _, rec := range d.pending {
		merged = append(merged, rec)
	}
	d.mu.Unlock()

	if len(merged) > 0 {
		if err := d.sink.UpsertBatch(ctx, merged); err != nil {
			return err
		}
	}

	d.mu.Lock()
	for _, rec := range merged {
		k := pendingKey{hourTS: rec.HourTS, sessionID: rec.SessionID, app: rec.AppName, iface: rec.Iface, isLAN: rec.IsLAN, proto: rec.Proto}
		cur, ok := d.pending[k]
		if !ok {
			continue
		}
		if cur.RXBytes <= rec.RXBytes && cur.TXBytes <= rec.TXBytes {
			delete(d.pending, k)
			continue
		}
		if cur.RXBytes > rec.RXBytes {
			cur.RXBytes -= rec.RXBytes
		} else {
			cur.RXBytes = 0
		}
		if cur.TXBytes > rec.TXBytes {
			cur.TXBytes -= rec.TXBytes
		} else {
			cur.TXBytes = 0
		}
		d.pending[k] = cur
	}
	t := now
	d.lastFlushAt = &t
	sid := d.sessionID
	d.mu.Unlock()
	d.updateBootSessionEnd(ctx, sid, now)
	return nil
}

func (d *Daemon) initBootSession(ctx context.Context, now time.Time) {
	mgr, ok := d.sink.(BootSessionManager)
	if !ok {
		return
	}
	bootID, bootTS := readCurrentBootInfo(now)
	if bootID == "" || bootTS <= 0 {
		return
	}
	id, err := mgr.EnsureBootSession(ctx, bootID, bootTS, now.Unix())
	if err != nil {
		d.logger.Error("ensure boot session failed", "err", err)
		return
	}
	d.mu.Lock()
	d.sessionID = id
	d.mu.Unlock()
}

func (d *Daemon) updateBootSessionEnd(ctx context.Context, sessionID int64, now time.Time) {
	if sessionID <= 0 {
		return
	}
	mgr, ok := d.sink.(BootSessionManager)
	if !ok {
		return
	}
	if err := mgr.UpdateBootSessionEnd(ctx, sessionID, now.Unix()); err != nil {
		d.logger.Error("update boot session end failed", "err", err)
	}
}

func readCurrentBootInfo(now time.Time) (string, int64) {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", 0
	}
	bootID := strings.TrimSpace(string(raw))
	if bootID == "" {
		return "", 0
	}
	var si unix.Sysinfo_t
	if err := unix.Sysinfo(&si); err != nil {
		return "", 0
	}
	return bootID, storage.BootTimeFromUptime(now, int64(si.Uptime)).Unix()
}

func (d *Daemon) pruneOnce(ctx context.Context) {
	if d.retentionDays <= 0 {
		return
	}
	cutoff := d.now().Add(-time.Duration(d.retentionDays) * 24 * time.Hour)
	d.mu.Lock()
	sid := d.sessionID
	d.mu.Unlock()

	var (
		deleted int64
		err     error
	)
	if pruner, ok := d.sink.(ActiveSessionPruner); ok && sid > 0 {
		deleted, err = pruner.PruneOlderThanWithActive(ctx, cutoff, sid)
	} else {
		deleted, err = d.sink.PruneOlderThan(ctx, cutoff)
	}
	if err != nil {
		d.logger.Error("prune failed", "err", err)
	} else if deleted > 0 {
		d.logger.Info("pruned old records", "deleted", deleted)
	}
}
