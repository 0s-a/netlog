package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/husam/netlog/internal/config"
)

func TestDefaultConfig(t *testing.T) {
	cfg := config.Default()
	if cfg.Storage.DBPath != "/var/lib/netlog/netlog.db" {
		t.Fatalf("unexpected default DBPath: %q", cfg.Storage.DBPath)
	}
	if cfg.Storage.FlushIntervalSec != 60 {
		t.Fatalf("unexpected default FlushIntervalSec: %d", cfg.Storage.FlushIntervalSec)
	}
	if cfg.Storage.RetentionDays != 180 {
		t.Fatalf("unexpected default RetentionDays: %d", cfg.Storage.RetentionDays)
	}
	if cfg.Network.Interface != "all" {
		t.Fatalf("unexpected default Interface: %q", cfg.Network.Interface)
	}
	if !cfg.Network.IgnoreLoopback || !cfg.Network.IgnoreLANIPv4 || !cfg.Network.IgnoreLANIPv6 {
		t.Fatalf("expected all local network ignores to default to true: %+v", cfg.Network)
	}
	if !cfg.Network.TrackLAN {
		t.Fatalf("expected TrackLAN to default to true: %+v", cfg.Network)
	}
}

func TestLoadMergesWithDefaults(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.toml")
	content := `
[storage]
flush_interval_sec = 15

[network]
interface = "enp2s0"
ignore_lan_ipv4 = false

[filtering]
excluded_apps = ["sshd", "avahi-daemon"]
`
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(p)
	if err != nil {
		t.Fatalf("Load returned unexpected error: %v", err)
	}

	if cfg.Storage.DBPath != "/var/lib/netlog/netlog.db" {
		t.Errorf("expected default DBPath preserved, got %q", cfg.Storage.DBPath)
	}
	if cfg.Storage.FlushIntervalSec != 15 {
		t.Errorf("expected FlushIntervalSec=15, got %d", cfg.Storage.FlushIntervalSec)
	}
	if cfg.Storage.RetentionDays != 180 {
		t.Errorf("expected default RetentionDays=180, got %d", cfg.Storage.RetentionDays)
	}
	if cfg.Network.Interface != "enp2s0" {
		t.Errorf("expected Interface=enp2s0, got %q", cfg.Network.Interface)
	}
	if cfg.Network.IgnoreLANIPv4 {
		t.Errorf("expected IgnoreLANIPv4=false")
	}
	if !cfg.Network.IgnoreLoopback || !cfg.Network.IgnoreLANIPv6 {
		t.Errorf("expected unspecified bools to stay true")
	}
	if len(cfg.Filtering.ExcludedApps) != 2 || cfg.Filtering.ExcludedApps[0] != "sshd" {
		t.Errorf("unexpected ExcludedApps: %v", cfg.Filtering.ExcludedApps)
	}
}

func TestLoadValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		toml string
	}{
		{
			name: "zero flush interval",
			toml: "[storage]\nflush_interval_sec = 0\n",
		},
		{
			name: "negative retention days",
			toml: "[storage]\nretention_days = -1\n",
		},
		{
			name: "empty db path",
			toml: "[storage]\ndb_path = \"   \"\n",
		},
		{
			name: "empty interface",
			toml: "[network]\ninterface = \"\"\n",
		},
		{
			name: "unknown key",
			toml: "[network]\nunknown_option = true\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(p, []byte(tc.toml), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := config.Load(p); err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
		})
	}
}

func TestLoadOrDefault(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nonexistent.toml")

	cfg, err := config.LoadOrDefault(missing, false)
	if err != nil {
		t.Fatalf("expected default when non-explicit path missing, got err: %v", err)
	}
	if cfg.Storage.FlushIntervalSec != 60 {
		t.Fatalf("expected default config")
	}

	if _, err := config.LoadOrDefault(missing, true); err == nil {
		t.Fatalf("expected error when explicit config path is missing")
	}
}
