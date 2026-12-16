package collector

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type procCacheKey struct {
	tgid uint32
	comm string
}

type cacheEntry struct {
	name      string
	expiresAt time.Time
}

// ProcResolver resolves a process TGID to its executable name via /proc/<tgid>/exe,
// falling back to the kernel-captured comm when the process has already exited.
type ProcResolver struct {
	mu       sync.Mutex
	cache    map[procCacheKey]cacheEntry
	maxSize  int
	ttl      time.Duration
	now      func() time.Time
	readlink func(string) (string, error)
}

// NewProcResolver returns a ProcResolver with default cache sizing and TTL.
func NewProcResolver() *ProcResolver {
	return NewProcResolverWithReader(4096, 5*time.Minute, time.Now, os.Readlink)
}

// NewProcResolverWithReader constructs a ProcResolver with injectable clock and readlink for testing.
func NewProcResolverWithReader(
	maxSize int,
	ttl time.Duration,
	now func() time.Time,
	readlink func(string) (string, error),
) *ProcResolver {
	return &ProcResolver{
		cache:    make(map[procCacheKey]cacheEntry, 256),
		maxSize:  maxSize,
		ttl:      ttl,
		now:      now,
		readlink: readlink,
	}
}

// Resolve returns the best-effort application name for (tgid, fallbackComm).
func (r *ProcResolver) Resolve(tgid uint32, fallbackComm string) string {
	comm := strings.TrimRight(fallbackComm, "\x00 ")
	if tgid == 0 {
		if comm == "" {
			return "kernel"
		}
		return comm
	}

	now := r.now()
	cacheKey := procCacheKey{tgid: tgid, comm: comm}
	r.mu.Lock()
	if entry, ok := r.cache[cacheKey]; ok && now.Before(entry.expiresAt) {
		r.mu.Unlock()
		return entry.name
	}
	r.mu.Unlock()

	exePath, err := r.readlink(fmt.Sprintf("/proc/%d/exe", tgid))
	resolved := comm
	if err == nil && exePath != "" {
		exePath = strings.TrimSuffix(exePath, " (deleted)")
		base := filepath.Base(exePath)
		if base != "" && base != "." && base != "/" {
			resolved = base
		}
	}
	if resolved == "" {
		resolved = fmt.Sprintf("pid-%d", tgid)
	}

	r.mu.Lock()
	if len(r.cache) >= r.maxSize {
		// Simple bounded reset avoids unbounded RSS growth on long-running daemons.
		clear(r.cache)
	}
	r.cache[cacheKey] = cacheEntry{
		name:      resolved,
		expiresAt: now.Add(r.ttl),
	}
	r.mu.Unlock()

	return resolved
}
