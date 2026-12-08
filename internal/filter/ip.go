package filter

import "net/netip"

// Options controls which local address ranges should be excluded from tracking.
type Options struct {
	IgnoreLoopback bool
	IgnoreLANIPv4  bool
	IgnoreLANIPv6  bool
}

var (
	lanIPv4Prefixes = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("169.254.0.0/16"),
	}

	lanIPv6Prefixes = []netip.Prefix{
		netip.MustParsePrefix("fc00::/7"),
		netip.MustParsePrefix("fe80::/10"),
	}
)

// ShouldIgnoreIP reports whether ip falls into an excluded local/loopback range.
// IPv4-mapped IPv6 addresses (e.g. ::ffff:192.168.1.1) are unmapped first.
func ShouldIgnoreIP(ip netip.Addr, opts Options) bool {
	if !ip.IsValid() {
		return false
	}
	ip = ip.Unmap()

	if opts.IgnoreLoopback && ip.IsLoopback() {
		return true
	}

	if ip.Is4() {
		if !opts.IgnoreLANIPv4 {
			return false
		}
		return matchesAnyPrefix(ip, lanIPv4Prefixes)
	}

	if ip.Is6() && opts.IgnoreLANIPv6 {
		return matchesAnyPrefix(ip, lanIPv6Prefixes)
	}

	return false
}

func matchesAnyPrefix(ip netip.Addr, prefixes []netip.Prefix) bool {
	for _, p := range prefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
