package collector

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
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

type appGroupRule struct {
	pattern  string
	isPrefix bool
	group    string
	custom   bool
}

var defaultAppGroups = map[string]string{
	// Firefox multi-process helpers
	"Isolated Web Co": "firefox",
	"Web Content":     "firefox",
	"WebExtensions":   "firefox",
	"Privileged Cont": "firefox",
	"RDD Process":     "firefox",
	"Socket Process":  "firefox",
	"Utility Process": "firefox",
	"firefox-bin":     "firefox",
	"firefox-esr":     "firefox",
	// Chrome / Chromium helpers
	"chrome_crashpad": "chrome",
	"chrome-sandbox":  "chrome",
	"nacl_helper":     "chrome",
	"google-chrome":   "chrome",
}

// ProcResolver resolves a process TGID to its executable name via /proc/<tgid>/exe,
// falling back to the kernel-captured comm when the process has already exited.
type ProcResolver struct {
	mu         sync.Mutex
	cache      map[procCacheKey]cacheEntry
	maxSize    int
	ttl        time.Duration
	groupRules []appGroupRule
	now        func() time.Time
	readlink   func(string) (string, error)
}

// NewProcResolver returns a ProcResolver with default cache sizing, TTL, and default app grouping.
func NewProcResolver() *ProcResolver {
	return NewProcResolverWithConfig(true, nil)
}

// NewProcResolverWithConfig returns a ProcResolver configured with app grouping rules.
func NewProcResolverWithConfig(groupApps bool, customGroups map[string]string) *ProcResolver {
	r := NewProcResolverWithReader(4096, 5*time.Minute, time.Now, os.Readlink)
	r.groupRules = buildGroupRules(groupApps, customGroups)
	return r
}

// NewProcResolverWithReader constructs a ProcResolver with injectable clock and readlink for testing.
func NewProcResolverWithReader(
	maxSize int,
	ttl time.Duration,
	now func() time.Time,
	readlink func(string) (string, error),
) *ProcResolver {
	if maxSize <= 0 {
		maxSize = 4096
	}
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if now == nil {
		now = time.Now
	}
	if readlink == nil {
		readlink = os.Readlink
	}
	return &ProcResolver{
		cache:    make(map[procCacheKey]cacheEntry, 256),
		maxSize:  maxSize,
		ttl:      ttl,
		now:      now,
		readlink: readlink,
	}
}

func buildGroupRules(groupApps bool, customGroups map[string]string) []appGroupRule {
	if !groupApps {
		return nil
	}
	rules := make([]appGroupRule, 0, len(defaultAppGroups)+len(customGroups))
	addRule := func(rawPattern, group string, custom bool) {
		p := strings.TrimSpace(rawPattern)
		g := strings.TrimSpace(group)
		if p == "" || g == "" {
			return
		}
		isPrefix := strings.HasSuffix(p, "*")
		if isPrefix {
			p = strings.TrimSuffix(p, "*")
			if p == "" {
				return
			}
		}
		rules = append(rules, appGroupRule{
			pattern:  p,
			isPrefix: isPrefix,
			group:    g,
			custom:   custom,
		})
	}

	trimmedCustom := make(map[string]string, len(customGroups))
	for p, g := range customGroups {
		tp := strings.TrimSpace(p)
		if tp == "" {
			continue
		}
		trimmedCustom[tp] = strings.TrimSpace(g)
	}

	for p, g := range trimmedCustom {
		addRule(p, g, true)
	}
	for p, g := range defaultAppGroups {
		if _, overridden := trimmedCustom[p]; !overridden {
			addRule(p, g, false)
		}
	}

	// Sort deterministically once at startup: custom rules first, exact matches before prefixes,
	// and longest pattern first so Go map iteration order never affects matching.
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].custom != rules[j].custom {
			return rules[i].custom
		}
		if rules[i].isPrefix != rules[j].isPrefix {
			return !rules[i].isPrefix
		}
		if len(rules[i].pattern) != len(rules[j].pattern) {
			return len(rules[i].pattern) > len(rules[j].pattern)
		}
		return rules[i].pattern < rules[j].pattern
	})
	return rules
}

func (r *ProcResolver) normalizeAppName(name string) string {
	for _, rule := range r.groupRules {
		if rule.isPrefix {
			if strings.HasPrefix(name, rule.pattern) {
				return rule.group
			}
		} else if name == rule.pattern {
			return rule.group
		}
	}
	return name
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
	entryTTL := r.ttl
	exeResolved := false
	if err == nil && exePath != "" {
		exePath = strings.TrimSuffix(exePath, " (deleted)")
		base := filepath.Base(exePath)
		if base != "" && base != "." && base != "/" {
			resolved = base
			exeResolved = true
		}
	}
	if !exeResolved && entryTTL > 15*time.Second {
		// Short TTL for exited or unreadable processes avoids polluting the cache.
		entryTTL = 15 * time.Second
	}
	if resolved == "" {
		resolved = fmt.Sprintf("pid-%d", tgid)
	}
	resolved = r.normalizeAppName(resolved)

	r.mu.Lock()
	if len(r.cache) >= r.maxSize {
		for k, v := range r.cache {
			if !now.Before(v.expiresAt) {
				delete(r.cache, k)
			}
		}
		if len(r.cache) >= r.maxSize {
			for k := range r.cache {
				delete(r.cache, k)
				break
			}
		}
	}
	r.cache[cacheKey] = cacheEntry{
		name:      resolved,
		expiresAt: now.Add(entryTTL),
	}
	r.mu.Unlock()

	return resolved
}
