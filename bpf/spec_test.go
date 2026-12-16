package bpf

import "testing"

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

	if _, ok := spec.Maps[NetlogMapTrafficStats]; !ok {
		t.Errorf("missing expected eBPF map %q", NetlogMapTrafficStats)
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
