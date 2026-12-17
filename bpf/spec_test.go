package bpf

import (
	"testing"
	"unsafe"

	"github.com/cilium/ebpf"
)

func TestLoadNetlogSpec(t *testing.T) {
	spec, err := LoadNetlog()
	if err != nil {
		t.Fatalf("LoadNetlog failed: %v", err)
	}

	requiredProgs := []string{
		NetlogProgFexitTcpSendmsg,
		NetlogProgFentryTcpCleanupRbuf,
		NetlogProgFexitUdpSendmsg,
		NetlogProgFexitUdpv6Sendmsg,
		NetlogProgFentrySkbConsumeUdp,
	}
	for _, name := range requiredProgs {
		if _, ok := spec.Programs[name]; !ok {
			t.Errorf("missing expected eBPF program %q", name)
		}
	}

	trafficMap, ok := spec.Maps[NetlogMapTrafficStats]
	if !ok {
		t.Errorf("missing expected eBPF map %q", NetlogMapTrafficStats)
	} else {
		if trafficMap.Type != ebpf.PerCPUHash {
			t.Errorf("expected traffic_stats type PerCPUHash, got %v", trafficMap.Type)
		}
		if trafficMap.MaxEntries != 4096 {
			t.Errorf("expected traffic_stats max_entries 4096, got %d", trafficMap.MaxEntries)
		}
	}
	if got := unsafe.Sizeof(NetlogTrafficKeyT{}); got != 28 {
		t.Errorf("expected NetlogTrafficKeyT size 28 bytes, got %d", got)
	}
	if _, ok := spec.Maps[NetlogMapDiagStats]; !ok {
		t.Errorf("missing expected eBPF map %q", NetlogMapDiagStats)
	}

	requiredVars := []string{
		NetlogVarIgnoreLoopback,
		NetlogVarIgnoreLanIpv4,
		NetlogVarIgnoreLanIpv6,
		NetlogVarTrackLan,
		NetlogVarTargetIfindex,
	}
	for _, name := range requiredVars {
		if _, ok := spec.Variables[name]; !ok {
			t.Errorf("missing expected eBPF variable %q", name)
		}
	}
}
