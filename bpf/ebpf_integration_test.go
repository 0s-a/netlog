//go:build integration

package bpf

import (
	"bytes"
	"io"
	"net"
	"os"
	"testing"
	"time"

	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/link"
)

func attachAll(t *testing.T, progs *NetlogPrograms) []link.Link {
	t.Helper()
	candidates := []*ebpf.Program{
		progs.FexitTcpSendmsg,
		progs.FentryTcpCleanupRbuf,
		progs.FexitUdpSendmsg,
		progs.FexitUdpv6Sendmsg,
		progs.FentrySkbConsumeUdp,
	}
	var links []link.Link
	for _, p := range candidates {
		l, err := link.AttachTracing(link.TracingOptions{Program: p})
		if err != nil {
			for _, prev := range links {
				_ = prev.Close()
			}
			t.Fatalf("AttachTracing(%v) failed: %v", p, err)
		}
		links = append(links, l)
	}
	return links
}

func sumStatsForTGID(t *testing.T, m *ebpf.Map, targetTGID uint32) (rx, tx uint64, ifindices map[uint32]bool) {
	t.Helper()
	ifindices = make(map[uint32]bool)
	var key NetlogTrafficKeyT
	var perCPU []NetlogTrafficValT
	iter := m.Iterate()
	for iter.Next(&key, &perCPU) {
		if key.Tgid != targetTGID {
			continue
		}
		ifindices[key.Ifindex] = true
		for _, v := range perCPU {
			rx += v.RxBytes
			tx += v.TxBytes
		}
	}
	if err := iter.Err(); err != nil {
		t.Fatalf("map iterate failed: %v", err)
	}
	return rx, tx, ifindices
}

func TestEBPFLoadAttachAndLoopbackFiltering(t *testing.T) {
	tgid := uint32(os.Getpid())

	// Phase 1: ignore_loopback = 1 must skip 127.0.0.1 traffic.
	spec, err := LoadNetlog()
	if err != nil {
		t.Fatalf("LoadNetlog: %v", err)
	}
	if err := spec.Variables[NetlogVarIgnoreLoopback].Set(uint8(1)); err != nil {
		t.Fatalf("set ignore_loopback: %v", err)
	}

	var objs NetlogObjects
	if err := spec.LoadAndAssign(&objs, nil); err != nil {
		t.Fatalf("LoadAndAssign (verifier/load): %v", err)
	}
	defer objs.Close()

	links := attachAll(t, &objs.NetlogPrograms)
	for _, l := range links {
		defer l.Close()
	}

	runTCPExchange(t, 4096)
	runUDPExchange(t, 1024)
	rx, tx, _ := sumStatsForTGID(t, objs.TrafficStats, tgid)
	if rx != 0 || tx != 0 {
		t.Fatalf("expected 0 loopback bytes when ignore_loopback=1, got rx=%d tx=%d", rx, tx)
	}

	// Phase 2: ignore_loopback = 0 must record TCP & UDP loopback traffic and resolve ifindex.
	spec2, err := LoadNetlog()
	if err != nil {
		t.Fatalf("LoadNetlog 2: %v", err)
	}
	if err := spec2.Variables[NetlogVarIgnoreLoopback].Set(uint8(0)); err != nil {
		t.Fatalf("set ignore_loopback=0: %v", err)
	}
	var objs2 NetlogObjects
	if err := spec2.LoadAndAssign(&objs2, nil); err != nil {
		t.Fatalf("LoadAndAssign 2: %v", err)
	}
	defer objs2.Close()

	links2 := attachAll(t, &objs2.NetlogPrograms)
	for _, l := range links2 {
		defer l.Close()
	}

	runTCPExchange(t, 4096)
	runUDPExchange(t, 1024)

	rx2, tx2, ifindices := sumStatsForTGID(t, objs2.TrafficStats, tgid)
	if rx2 < 4096+1024 || tx2 < 4096+1024 {
		t.Fatalf("expected >=5120 rx & tx bytes for TCP+UDP loopback, got rx=%d tx=%d", rx2, tx2)
	}
	t.Logf("observed TGID=%d rx=%d tx=%d ifindices=%v", tgid, rx2, tx2, ifindices)
}

func runTCPExchange(t *testing.T, size int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	payload := bytes.Repeat([]byte("A"), size)
	done := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		_, err = io.ReadFull(conn, make([]byte, size))
		done <- err
	}()

	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(payload); err != nil {
		c.Close()
		t.Fatal(err)
	}
	c.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func runUDPExchange(t *testing.T, size int) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()

	payload := bytes.Repeat([]byte("U"), size)
	c, err := net.Dial("udp", pc.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if _, err := c.Write(payload); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, size+64)
	_ = pc.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := pc.ReadFrom(buf); err != nil {
		t.Fatal(err)
	}
}
