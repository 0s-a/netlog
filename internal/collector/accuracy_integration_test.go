//go:build integration

package collector_test

import (
	"bytes"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/husam/netlog/internal/collector"
	"github.com/husam/netlog/internal/config"
)

func readNetStat(t *testing.T, iface, stat string) uint64 {
	t.Helper()
	b, err := os.ReadFile("/sys/class/net/" + iface + "/statistics/" + stat)
	if err != nil {
		t.Fatalf("read sysfs stat %s/%s: %v", iface, stat, err)
	}
	v, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		t.Fatalf("parse sysfs stat %s/%s: %v", iface, stat, err)
	}
	return v
}

func TestCollectorAccuracyAgainstSysfsLoopback(t *testing.T) {
	cfg := config.Default()
	cfg.Network.Interface = "lo"
	cfg.Network.IgnoreLoopback = false

	coll, err := collector.New(cfg)
	if err != nil {
		t.Fatalf("collector.New: %v", err)
	}
	defer coll.Close()

	// Drain any baseline traffic before starting measurement.
	if _, err := coll.Flush(time.Now()); err != nil {
		t.Fatalf("initial flush: %v", err)
	}

	const transferBytes = 10 * 1024 * 1024 // 10 MiB
	sysTXBefore := readNetStat(t, "lo", "tx_bytes")
	sysRXBefore := readNetStat(t, "lo", "rx_bytes")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	done := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		_, err = io.CopyN(io.Discard, conn, transferBytes)
		done <- err
	}()

	conn, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	chunk := bytes.Repeat([]byte("N"), 64*1024)
	remaining := transferBytes
	for remaining > 0 {
		n := len(chunk)
		if remaining < n {
			n = remaining
		}
		if _, err := conn.Write(chunk[:n]); err != nil {
			conn.Close()
			t.Fatal(err)
		}
		remaining -= n
	}
	conn.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	records, err := coll.Flush(time.Now())
	if err != nil {
		t.Fatalf("flush: %v", err)
	}
	sysTXDelta := readNetStat(t, "lo", "tx_bytes") - sysTXBefore
	sysRXDelta := readNetStat(t, "lo", "rx_bytes") - sysRXBefore

	var recordedRX, recordedTX uint64
	for _, r := range records {
		recordedRX += r.RXBytes
		recordedTX += r.TXBytes
	}

	if recordedTX < transferBytes || recordedRX < transferBytes {
		t.Fatalf("recorded bytes too low: rx=%d tx=%d (expected >= %d)", recordedRX, recordedTX, transferBytes)
	}

	diffTX := float64(int64(sysTXDelta)-int64(recordedTX)) / float64(sysTXDelta) * 100
	if diffTX < 0 {
		diffTX = -diffTX
	}
	diffRX := float64(int64(sysRXDelta)-int64(recordedRX)) / float64(sysRXDelta) * 100
	if diffRX < 0 {
		diffRX = -diffRX
	}

	t.Logf("sysfs lo delta: rx=%d tx=%d | collector: rx=%d tx=%d | diff: rx=%.2f%% tx=%.2f%%",
		sysRXDelta, sysTXDelta, recordedRX, recordedTX, diffRX, diffTX)

	if diffTX > 5.0 || diffRX > 5.0 {
		t.Fatalf("accuracy error exceeded 5%% threshold: rx=%.2f%% tx=%.2f%%", diffRX, diffTX)
	}
}
