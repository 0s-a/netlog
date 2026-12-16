package config

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
)

// DefaultPath is the standard configuration file path for netlogd and netlog.
const DefaultPath = "/etc/netlog/config.toml"

// Config holds the full runtime configuration for netlogd and netlog.
type Config struct {
	Storage   StorageConfig   `toml:"storage"`
	Network   NetworkConfig   `toml:"network"`
	Filtering FilteringConfig `toml:"filtering"`
}

// StorageConfig configures SQLite persistence, batching, and data retention.
type StorageConfig struct {
	DBPath           string `toml:"db_path"`
	FlushIntervalSec int    `toml:"flush_interval_sec"`
	RetentionDays    int    `toml:"retention_days"`
}

// NetworkConfig configures interface selection and local traffic filtering.
type NetworkConfig struct {
	Interface      string `toml:"interface"`
	IgnoreLoopback bool   `toml:"ignore_loopback"`
	IgnoreLANIPv4  bool   `toml:"ignore_lan_ipv4"`
	IgnoreLANIPv6  bool   `toml:"ignore_lan_ipv6"`
	TrackLAN       bool   `toml:"track_lan"`
}

// FilteringConfig configures application-level exclusions and process grouping.
type FilteringConfig struct {
	ExcludedApps []string          `toml:"excluded_apps"`
	GroupApps    bool              `toml:"group_apps"`
	AppGroups    map[string]string `toml:"app_groups"`
}

// Default returns a Config populated with safe default values.
func Default() Config {
	return Config{
		Storage: StorageConfig{
			DBPath:           "/var/lib/netlog/netlog.db",
			FlushIntervalSec: 60,
			RetentionDays:    180,
		},
		Network: NetworkConfig{
			Interface:      "all",
			IgnoreLoopback: true,
			IgnoreLANIPv4:  true,
			IgnoreLANIPv6:  true,
			TrackLAN:       false,
		},
		Filtering: FilteringConfig{
			ExcludedApps: nil,
			GroupApps:    true,
			AppGroups:    nil,
		},
	}
}

// Load reads and validates configuration from a TOML file, merging onto defaults.
func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config %q: %w", path, err)
	}

	md, err := toml.Decode(string(data), &cfg)
	if err != nil {
		return Config{}, fmt.Errorf("decode config %q: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return Config{}, fmt.Errorf("unknown config key(s) in %q: %v", path, undecoded)
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// LoadOrDefault loads the config file if present. When explicit is false and the
// file does not exist, Default() is returned without error.
func LoadOrDefault(path string, explicit bool) (Config, error) {
	cfg, err := Load(path)
	if err != nil {
		if !explicit && errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks configuration invariants and trims string fields.
func (c *Config) Validate() error {
	c.Storage.DBPath = strings.TrimSpace(c.Storage.DBPath)
	if c.Storage.DBPath == "" {
		return errors.New("config: storage.db_path must not be empty")
	}
	if c.Storage.FlushIntervalSec <= 0 {
		return fmt.Errorf("config: storage.flush_interval_sec must be > 0 (got %d)", c.Storage.FlushIntervalSec)
	}
	if c.Storage.RetentionDays < 0 {
		return fmt.Errorf("config: storage.retention_days must be >= 0 (got %d)", c.Storage.RetentionDays)
	}

	c.Network.Interface = strings.TrimSpace(c.Network.Interface)
	if c.Network.Interface == "" || strings.ContainsAny(c.Network.Interface, " \t\n") {
		return fmt.Errorf("config: network.interface %q is invalid", c.Network.Interface)
	}

	for i, app := range c.Filtering.ExcludedApps {
		c.Filtering.ExcludedApps[i] = strings.TrimSpace(app)
	}
	if len(c.Filtering.AppGroups) > 0 {
		cleaned := make(map[string]string, len(c.Filtering.AppGroups))
		for k, v := range c.Filtering.AppGroups {
			ck := strings.TrimSpace(k)
			cv := strings.TrimSpace(v)
			if ck == "" || cv == "" {
				return fmt.Errorf("config: filtering.app_groups entries must have non-empty key and value (got %q -> %q)", k, v)
			}
			cleaned[ck] = cv
		}
		c.Filtering.AppGroups = cleaned
	}
	return nil
}
