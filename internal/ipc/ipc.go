package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DefaultSocketPath is the standard Unix domain socket path for netlogd.
const DefaultSocketPath = "/run/netlog/netlogd.sock"

const maxLiveClients = 32

// StatusResponse reports daemon health, uptime, and eBPF diagnostics.
type StatusResponse struct {
	Running      bool       `json:"running"`
	PID          int        `json:"pid"`
	UptimeSec    int64      `json:"uptime_sec"`
	LastFlushAt  *time.Time `json:"last_flush_at,omitempty"`
	MapFullDrops uint64     `json:"map_full_drops"`
	LiveClients  int        `json:"live_clients"`
}

// LiveSample represents 1-second traffic deltas for one (app, iface, is_lan, proto) tuple.
type LiveSample struct {
	App     string `json:"app"`
	Iface   string `json:"iface"`
	IsLAN   bool   `json:"is_lan,omitempty"`
	Proto   string `json:"proto,omitempty"`
	RXBytes uint64 `json:"rx_bytes"`
	TXBytes uint64 `json:"tx_bytes"`
}

// LiveTick is a single 1-second snapshot streamed over GET /live.
type LiveTick struct {
	Timestamp time.Time    `json:"timestamp"`
	Samples   []LiveSample `json:"samples"`
}

// StatusFunc returns the current daemon status snapshot.
type StatusFunc func() StatusResponse

// Server exposes daemon status and live traffic streaming over a Unix domain socket.
type Server struct {
	sockPath   string
	listener   net.Listener
	httpSrv    *http.Server
	statusFn   StatusFunc
	onClients  func(int)
	mu         sync.Mutex
	clients    map[chan LiveTick]struct{}
}

// NewServer creates and binds a Unix domain socket server at sockPath.
func NewServer(sockPath string, statusFn StatusFunc, onClients func(int)) (*Server, error) {
	if sockPath == "" {
		sockPath = DefaultSocketPath
	}
	if err := os.MkdirAll(filepath.Dir(sockPath), 0o750); err != nil {
		return nil, fmt.Errorf("create socket directory: %w", err)
	}
	if err := os.Remove(sockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("remove stale socket %q: %w", sockPath, err)
	}

	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, fmt.Errorf("listen unix %q: %w", sockPath, err)
	}
	// Ensure group members (e.g. netlog group) can connect even when daemon runs with UMask=0027.
	if err := os.Chmod(sockPath, 0o660); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("chmod socket %q: %w", sockPath, err)
	}

	s := &Server{
		sockPath:  sockPath,
		listener:  ln,
		statusFn:  statusFn,
		onClients: onClients,
		clients:   make(map[chan LiveTick]struct{}),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", s.handleStatus)
	mux.HandleFunc("GET /live", s.handleLive)

	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	return s, nil
}

// Serve accepts connections until Shutdown or Close is called.
func (s *Server) Serve() error {
	err := s.httpSrv.Serve(s.listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown gracefully stops the UDS HTTP server and removes the socket file.
func (s *Server) Shutdown(ctx context.Context) error {
	err := s.httpSrv.Shutdown(ctx)
	if rmErr := os.Remove(s.sockPath); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) && err == nil {
		err = rmErr
	}
	return err
}

// Broadcast sends a live tick to all connected /live subscribers without blocking.
func (s *Server) Broadcast(tick LiveTick) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ch := range s.clients {
		select {
		case ch <- tick:
		default:
			// Drop slow consumer tick to avoid stalling the daemon loop.
		}
	}
}

// ClientCount returns the number of active /live subscribers.
func (s *Server) ClientCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.clients)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	var resp StatusResponse
	if s.statusFn != nil {
		resp = s.statusFn()
	}
	resp.Running = true
	resp.LiveClients = s.ClientCount()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		http.Error(w, "encode status response", http.StatusInternalServerError)
	}
}

func (s *Server) handleLive(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	ch := make(chan LiveTick, 8)
	s.mu.Lock()
	if len(s.clients) >= maxLiveClients {
		s.mu.Unlock()
		http.Error(w, "too many live subscribers", http.StatusServiceUnavailable)
		return
	}
	s.clients[ch] = struct{}{}
	if s.onClients != nil {
		s.onClients(len(s.clients))
	}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.clients, ch)
		if s.onClients != nil {
			s.onClients(len(s.clients))
		}
		s.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	enc := json.NewEncoder(w)
	for {
		select {
		case <-r.Context().Done():
			return
		case tick := <-ch:
			if err := enc.Encode(tick); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func newUnixClient(sockPath string) *http.Client {
	if sockPath == "" {
		sockPath = DefaultSocketPath
	}
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		},
	}
}

// FetchStatus queries GET /status over the Unix domain socket.
func FetchStatus(ctx context.Context, sockPath string) (StatusResponse, error) {
	client := newUnixClient(sockPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://netlogd/status", nil)
	if err != nil {
		return StatusResponse{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return StatusResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return StatusResponse{}, fmt.Errorf("unexpected status code %d", resp.StatusCode)
	}
	var out StatusResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return StatusResponse{}, fmt.Errorf("decode status: %w", err)
	}
	return out, nil
}

// StreamLive connects to GET /live and invokes onTick for each received snapshot until ctx is canceled.
func StreamLive(ctx context.Context, sockPath string, onTick func(LiveTick) error) error {
	client := newUnixClient(sockPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://netlogd/live", nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status code %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var tick LiveTick
		if err := json.Unmarshal(line, &tick); err != nil {
			return fmt.Errorf("decode live tick: %w", err)
		}
		if err := onTick(tick); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}
