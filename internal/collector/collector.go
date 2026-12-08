package collector

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/link"
	"github.com/husam/netlog/bpf"
	"github.com/husam/netlog/internal/config"
	"github.com/husam/netlog/internal/storage"
)

// RawEntry holds summed per-CPU byte counters read from the eBPF map for one key.
type RawEntry struct {
	Tgid    uint32
	Comm    string
	RXBytes uint64
	TXBytes uint64
}

// Collector manages the eBPF programs, links, and periodic aggregation of per-app traffic.
type Collector struct {
	objs     bpf.NetlogObjects
	links    []link.Link
	resolver *ProcResolver
	excluded map[string]struct{}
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
	}
	for name, val := range vars {
		if err := spec.Variables[name].Set(val); err != nil {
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

	excluded := make(map[string]struct{}, len(cfg.Filtering.ExcludedApps))
	for _, app := range cfg.Filtering.ExcludedApps {
		if a := strings.TrimSpace(app); a != "" {
			excluded[a] = struct{}{}
		}
	}

	return &Collector{
		objs:     objs,
		links:    links,
		resolver: NewProcResolver(),
		excluded: excluded,
	}, nil
}

// Flush drains all accumulated traffic entries from the eBPF map and aggregates them by app.
func (c *Collector) Flush(now time.Time) ([]storage.TrafficRecord, error) {
	var keys []bpf.NetlogTrafficKeyT
	var entries []RawEntry

	var key bpf.NetlogTrafficKeyT
	var perCPU []bpf.NetlogTrafficValT
	iter := c.objs.TrafficStats.Iterate()
	for iter.Next(&key, &perCPU) {
		var rx, tx uint64
		for _, v := range perCPU {
			rx += v.RxBytes
			tx += v.TxBytes
		}
		keys = append(keys, key)
		entries = append(entries, RawEntry{
			Tgid:    key.Tgid,
			Comm:    cString(key.Comm[:]),
			RXBytes: rx,
			TXBytes: tx,
		})
	}
	if err := iter.Err(); err != nil {
		return nil, fmt.Errorf("iterate traffic_stats: %w", err)
	}

	for i := range keys {
		if err := c.objs.TrafficStats.Delete(&keys[i]); err != nil && !errors.Is(err, ebpf.ErrKeyNotExist) {
			return nil, fmt.Errorf("delete traffic_stats key: %w", err)
		}
	}

	return AggregateEntries(entries, now, c.resolver, c.excluded), nil
}

// Close detaches all eBPF links and releases kernel resources.
func (c *Collector) Close() error {
	var errs []error
	for _, l := range c.links {
		if err := l.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if err := c.objs.Close(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// AggregateEntries resolves process names, filters excluded apps, and sums bytes per app for hour(now).
func AggregateEntries(
	entries []RawEntry,
	now time.Time,
	resolver *ProcResolver,
	excluded map[string]struct{},
) []storage.TrafficRecord {
	if len(entries) == 0 {
		return nil
	}

	hourTS := storage.HourBucket(now)
	totals := make(map[string]storage.TrafficRecord, len(entries))
	for _, e := range entries {
		if e.RXBytes == 0 && e.TXBytes == 0 {
			continue
		}
		app := resolver.Resolve(e.Tgid, e.Comm)
		if _, skip := excluded[app]; skip {
			continue
		}
		rec := totals[app]
		rec.HourTS = hourTS
		rec.AppName = app
		rec.RXBytes += e.RXBytes
		rec.TXBytes += e.TXBytes
		totals[app] = rec
	}

	out := make([]storage.TrafficRecord, 0, len(totals))
	for _, rec := range totals {
		out = append(out, rec)
	}
	return out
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
