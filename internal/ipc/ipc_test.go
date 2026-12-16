package ipc_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/husam/netlog/internal/ipc"
)

func TestIPCStatusAndLive(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "netlogd.sock")
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

	clientEvents := make(chan int, 4)
	srv, err := ipc.NewServer(sockPath, func() ipc.StatusResponse {
		return ipc.StatusResponse{
			PID:          1234,
			UptimeSec:    42,
			LastFlushAt:  &now,
			MapFullDrops: 3,
		}
	}, func(n int) {
		clientEvents <- n
	})
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}

	info, err := os.Stat(sockPath)
	if err != nil {
		t.Fatalf("stat socket: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o660 {
		t.Fatalf("expected socket mode 0660, got %04o", perm)
	}

	go func() {
		_ = srv.Serve()
	}()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	st, err := ipc.FetchStatus(context.Background(), sockPath)
	if err != nil {
		t.Fatalf("FetchStatus failed: %v", err)
	}
	if !st.Running || st.PID != 1234 || st.MapFullDrops != 3 {
		t.Fatalf("unexpected status: %+v", st)
	}

	liveCtx, cancelLive := context.WithCancel(context.Background())
	defer cancelLive()

	gotTick := make(chan ipc.LiveTick, 1)
	errCh := make(chan error, 1)
	go func() {
		errCh <- ipc.StreamLive(liveCtx, sockPath, func(tick ipc.LiveTick) error {
			gotTick <- tick
			cancelLive()
			return nil
		})
	}()

	select {
	case cnt := <-clientEvents:
		if cnt != 1 {
			t.Fatalf("expected 1 live client, got %d", cnt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for live subscriber")
	}

	srv.Broadcast(ipc.LiveTick{
		Timestamp: now,
		Samples: []ipc.LiveSample{
			{App: "curl", Iface: "eth0", RXBytes: 1024, TXBytes: 256},
		},
	})

	select {
	case tick := <-gotTick:
		if len(tick.Samples) != 1 || tick.Samples[0].App != "curl" || tick.Samples[0].RXBytes != 1024 {
			t.Fatalf("unexpected live tick: %+v", tick)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for live tick")
	}

	if err := <-errCh; err != nil {
		t.Fatalf("StreamLive returned error: %v", err)
	}
}
