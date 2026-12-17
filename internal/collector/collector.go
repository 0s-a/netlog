package collector

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/link"
	"github.com/husam/netlog/bpf"
	"github.com/husam/netlog/internal/config"
	"github.com/husam/netlog/internal/storage"
)

const flushBatchSize = 512

// DiagStats holds in-kernel diagnostic counters from the eBPF diag_stats map.
type DiagStats struct {
	MapFullDrops uint64
}

// RawEntry holds summed per-CPU byte counters read from the eBPF map for one key.
type RawEntry struct {
	Tgid    uint32
	Ifindex uint32
	IsLAN   bool
	Proto   uint8
	Comm    string
	RXBytes uint64
	TXBytes uint64
}

// Collector manages the eBPF programs, links, and periodic aggregation of per-app traffic.
type Collector struct {
	objs      bpf.NetlogObjects
	links     []link.Link
	resolver  *ProcResolver
	ifaceRes  *IfaceResolver
	excluded  map[string]struct{}
	flushMu   sync.Mutex
	closed    bool
	closeOnce sync.Once
	closeErr  error
	numCPUs   int
	batchKeys []bpf.NetlogTrafficKeyT
	batchVals []bpf.NetlogTrafficValT
}

type ifaceCacheEntry struct {
	name      string
	expiresAt time.Time
}

// IfaceResolver caches kernel interface index to name mappings.
type IfaceResolver struct {
	mu     sync.Mutex
	cache  map[uint32]ifaceCacheEntry
	lookup func(int) (*net.Interface, error)
}

// NewIfaceResolver creates an IfaceResolver backed by net.InterfaceByIndex.
func NewIfaceResolver() *IfaceResolver {
	return &IfaceResolver{
		cache:  make(map[uint32]ifaceCacheEntry, 16),
		lookup: net.InterfaceByIndex,
	}
}

// Resolve returns the interface name for ifindex, or "unknown" when ifindex is 0 or unresolved.
func (r *IfaceResolver) Resolve(ifindex uint32) string {
	if r == nil || ifindex == 0 {
		return "unknown"
	}
	now := time.Now()
	r.mu.Lock()
	if entry, ok := r.cache[ifindex]; ok && now.Before(entry.expiresAt) {
		r.mu.Unlock()
		return entry.name
	}
	r.mu.Unlock()

	name := "unknown"
	ttl := 15 * time.Second
	if iface, err := r.lookup(int(ifindex)); err == nil && iface != nil && iface.Name != "" {
		name = iface.Name
		ttl = 5 * time.Minute
	}

	r.mu.Lock()
	if len(r.cache) >= 256 {
		clear(r.cache)
	}
	r.cache[ifindex] = ifaceCacheEntry{name: name, expiresAt: now.Add(ttl)}
	r.mu.Unlock()
	return name
}

// New loads and attaches the netlog eBPF programs configured according to cfg.
func New(cfg config.Config) (*Collector, error) {
	var targetIfindex uint32
	if cfg.Network.Interface != "" && cfg.Network.Interface != "all" {
		iface, err := net.InterfaceByName(cfg.Network.Interface)
		if err != nil {
			return nil, fmt.Errorf("lookup interface %q: %w", cfg.Network.Interface, err)
		}
		targetIfindex = uint32(iface.Index)
	}

	spec, err := bpf.LoadNetlog()
	if err != nil {
		return nil, fmt.Errorf("load eBPF spec: %w", err)
	}

	vars := map[string]any{
		bpf.NetlogVarTargetIfindex:  targetIfindex,
		bpf.NetlogVarIgnoreLoopback: boolToU8(cfg.Network.IgnoreLoopback),
		bpf.NetlogVarIgnoreLanIpv4:  boolToU8(cfg.Network.IgnoreLANIPv4),
		bpf.NetlogVarIgnoreLanIpv6:  boolToU8(cfg.Network.IgnoreLANIPv6),
		bpf.NetlogVarTrackLan:       boolToU8(cfg.Network.TrackLAN),
	}
	for name, val := range vars {
		v, ok := spec.Variables[name]
		if !ok || v == nil {
			return nil, fmt.Errorf("missing eBPF variable %s", name)
		}
		if err := v.Set(val); err != nil {
			return nil, fmt.Errorf("set eBPF variable %s: %w", name, err)
		}
	}

	var objs bpf.NetlogObjects
	if err := spec.LoadAndAssign(&objs, nil); err != nil {
		return nil, fmt.Errorf("load eBPF objects: %w", err)
	}

	progs := []*ebpf.Program{
		objs.FexitTcpSendmsg,
		objs.FentryTcpCleanupRbuf,
		objs.FexitUdpSendmsg,
		objs.FexitUdpv6Sendmsg,
		objs.FentrySkbConsumeUdp,
	}
	links := make([]link.Link, 0, len(progs))
	for _, p := range progs {
		l, err := link.AttachTracing(link.TracingOptions{Program: p})
		if err != nil {
			for _, prev := range links {
				_ = prev.Close()
			}
			_ = objs.Close()
			return nil, fmt.Errorf("attach tracing program: %w", err)
		}
		links = append(links, l)
	}

	numCPUs, err := ebpf.PossibleCPU()
	if err != nil {
		for _, l := range links {
			_ = l.Close()
		}
		_ = objs.Close()
		return nil, fmt.Errorf("detect possible CPUs: %w", err)
	}

	excluded := make(map[string]struct{}, len(cfg.Filtering.ExcludedApps))
	for _, app := range cfg.Filtering.ExcludedApps {
		if a := strings.TrimSpace(app); a != "" {
			excluded[a] = struct{}{}
		}
	}

	// Reclaim temporary BTF parsing allocations immediately after LoadAndAssign.
	debug.FreeOSMemory()

	return &Collector{
		objs:      objs,
		links:     links,
		resolver:  NewProcResolverWithConfig(cfg.Filtering.GroupApps, cfg.Filtering.AppGroups),
		ifaceRes:  NewIfaceResolver(),
		excluded:  excluded,
		numCPUs:   numCPUs,
		batchKeys: make([]bpf.NetlogTrafficKeyT, flushBatchSize),
		batchVals: make([]bpf.NetlogTrafficValT, flushBatchSize*numCPUs),
	}, nil
}

// Flush drains all accumulated traffic entries from the eBPF map and aggregates them by app.
func (c *Collector) Flush(now time.Time) ([]storage.TrafficRecord, error) {
	c.flushMu.Lock()
	defer c.flushMu.Unlock()
	if c.closed {
		return nil, errors.New("collector is closed")
	}

	var entries []RawEntry
	var cursor ebpf.MapBatchCursor

	for {
		count, err := c.objs.TrafficStats.BatchLookupAndDelete(&cursor, c.batchKeys, c.batchVals, nil)
		for i := 0; i < count; i++ {
			key := c.batchKeys[i]
			perCPU := c.batchVals[i*c.numCPUs : (i+1)*c.numCPUs]
			var rx, tx uint64
			for _, v := range perCPU {
				rx += v.RxBytes
				tx += v.TxBytes
			}
			entries = append(entries, RawEntry{
				Tgid:    key.Tgid,
				Ifindex: key.Ifindex,
				IsLAN:   key.IsLan != 0,
				Proto:   key.Proto,
				Comm:    cString(key.Comm[:]),
				RXBytes: rx,
				TXBytes: tx,
			})
		}
		if err != nil {
			if errors.Is(err, ebpf.ErrKeyNotExist) {
				break
			}
			partial := AggregateEntriesWithIface(entries, now, c.resolver, c.ifaceRes, c.excluded)
			return partial, fmt.Errorf("batch lookup and delete traffic_stats: %w", err)
		}
	}

	return AggregateEntriesWithIface(entries, now, c.resolver, c.ifaceRes, c.excluded), nil
}

// DiagStats reads and sums the in-kernel diagnostic counters across all CPUs.
func (c *Collector) DiagStats() (DiagStats, error) {
	c.flushMu.Lock()
	defer c.flushMu.Unlock()
	if c.closed {
		return DiagStats{}, errors.New("collector is closed")
	}
	var key uint32
	var perCPU []bpf.NetlogDiagStatsT
	if err := c.objs.DiagStats.Lookup(&key, &perCPU); err != nil {
		return DiagStats{}, fmt.Errorf("lookup diag_stats: %w", err)
	}
	var out DiagStats
	for _, v := range perCPU {
		out.MapFullDrops += v.MapFullDrops
	}
	return out, nil
}

// Close detaches all eBPF links and releases kernel resources.
func (c *Collector) Close() error {
	c.closeOnce.Do(func() {
		c.flushMu.Lock()
		defer c.flushMu.Unlock()
		c.closed = true
		var errs []error
		for _, l := range c.links {
			if err := l.Close(); err != nil {
				errs = append(errs, err)
			}
		}
		if err := c.objs.Close(); err != nil {
			errs = append(errs, err)
		}
		c.closeErr = errors.Join(errs...)
	})
	return c.closeErr
}

// AggregateEntries resolves process names, filters excluded apps, and sums bytes per app for hour(now).
func AggregateEntries(
	entries []RawEntry,
	now time.Time,
	resolver *ProcResolver,
	excluded map[string]struct{},
) []storage.TrafficRecord {
	return AggregateEntriesWithIface(entries, now, resolver, nil, excluded)
}

// AggregateEntriesWithIface resolves process and interface names, filters excluded apps, and sums bytes per (app, iface) for hour(now).
func AggregateEntriesWithIface(
	entries []RawEntry,
	now time.Time,
	resolver *ProcResolver,
	ifaceRes *IfaceResolver,
	excluded map[string]struct{},
) []storage.TrafficRecord {
	if len(entries) == 0 {
		return nil
	}

	type aggKey struct {
		app   string
		iface string
		isLAN bool
		proto string
	}

	hourTS := storage.HourBucket(now)
	totals := make(map[aggKey]storage.TrafficRecord, len(entries))
	for _, e := range entries {
		if e.RXBytes == 0 && e.TXBytes == 0 {
			continue
		}
		var app string
		if resolver != nil {
			app = resolver.Resolve(e.Tgid, e.Comm)
		} else {
			app = strings.TrimRight(e.Comm, "\x00 ")
			if app == "" {
				app = fmt.Sprintf("pid-%d", e.Tgid)
			}
		}
		if _, skip := excluded[app]; skip {
			continue
		}
		iface := ""
		if ifaceRes != nil {
			iface = ifaceRes.Resolve(e.Ifindex)
		}
		proto := protoName(e.Proto)
		k := aggKey{app: app, iface: iface, isLAN: e.IsLAN, proto: proto}
		rec := totals[k]
		rec.HourTS = hourTS
		rec.AppName = app
		rec.Iface = iface
		rec.IsLAN = e.IsLAN
		rec.Proto = proto
		rec.RXBytes += e.RXBytes
		rec.TXBytes += e.TXBytes
		totals[k] = rec
	}

	out := make([]storage.TrafficRecord, 0, len(totals))
	for _, rec := range totals {
		out = append(out, rec)
	}
	return out
}

func protoName(proto uint8) string {
	switch proto {
	case 6:
		return "tcp"
	case 17:
		return "udp"
	default:
		return "unknown"
	}
}

func boolToU8(b bool) uint8 {
	if b {
		return 1
	}
	return 0
}

func cString(b []uint8) string {
	if idx := bytes.IndexByte(b, 0); idx >= 0 {
		return string(b[:idx])
	}
	return string(b)
}
