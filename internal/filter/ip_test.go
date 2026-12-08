package filter_test

import (
	"net/netip"
	"testing"

	"github.com/husam/netlog/internal/filter"
)

func TestShouldIgnoreIP(t *testing.T) {
	allEnabled := filter.Options{
		IgnoreLoopback: true,
		IgnoreLANIPv4:  true,
		IgnoreLANIPv6:  true,
	}

	tests := []struct {
		name string
		ip   string
		opts filter.Options
		want bool
	}{
		// Loopback
		{"ipv4 loopback start", "127.0.0.1", allEnabled, true},
		{"ipv4 loopback end", "127.255.255.254", allEnabled, true},
		{"ipv6 loopback", "::1", allEnabled, true},
		{"ipv4-mapped loopback", "::ffff:127.0.0.1", allEnabled, true},
		{"loopback allowed when disabled", "127.0.0.1", filter.Options{}, false},

		// RFC1918 & IPv4 Link-Local
		{"10.0.0.0/8 inside", "10.25.0.1", allEnabled, true},
		{"172.16.0.0/12 inside low", "172.16.0.1", allEnabled, true},
		{"172.16.0.0/12 inside high", "172.31.255.254", allEnabled, true},
		{"172.16.0.0/12 outside low", "172.15.255.255", allEnabled, false},
		{"172.16.0.0/12 outside high", "172.32.0.1", allEnabled, false},
		{"192.168.0.0/16 inside", "192.168.1.42", allEnabled, true},
		{"169.254.0.0/16 link local", "169.254.10.20", allEnabled, true},
		{"ipv4-mapped lan", "::ffff:192.168.1.1", allEnabled, true},
		{"lan ipv4 allowed when disabled", "192.168.1.1", filter.Options{IgnoreLoopback: true}, false},

		// IPv6 ULA & Link-Local
		{"ipv6 ULA fc00", "fc00::1", allEnabled, true},
		{"ipv6 ULA fd00", "fd12:3456:789a::1", allEnabled, true},
		{"ipv6 link-local fe80", "fe80::1ff:fe23:4567:890a", allEnabled, true},
		{"ipv6 ULA allowed when disabled", "fd12::1", filter.Options{IgnoreLoopback: true}, false},

		// Public internet IPs
		{"public ipv4 google dns", "8.8.8.8", allEnabled, false},
		{"public ipv4 cloudflare", "1.1.1.1", allEnabled, false},
		{"public ipv6 google dns", "2001:4860:4860::8888", allEnabled, false},
		{"public ipv4-mapped", "::ffff:8.8.8.8", allEnabled, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			addr := netip.MustParseAddr(tc.ip)
			got := filter.ShouldIgnoreIP(addr, tc.opts)
			if got != tc.want {
				t.Fatalf("ShouldIgnoreIP(%s, %+v) = %v, want %v", tc.ip, tc.opts, got, tc.want)
			}
		})
	}
}
