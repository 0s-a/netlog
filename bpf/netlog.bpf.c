//go:build ignore

#include "vmlinux.h"
#include <bpf/bpf_helpers.h>
#include <bpf/bpf_tracing.h>
#include <bpf/bpf_core_read.h>
#include <bpf/bpf_endian.h>

char LICENSE[] SEC("license") = "Dual MIT/GPL";

#define AF_INET  2
#define AF_INET6 10

// Configuration injected from user-space before LoadAndAssign.
volatile const __u32 target_ifindex = 0; // 0 means all interfaces
volatile const __u8  ignore_loopback = 1;
volatile const __u8  ignore_lan_ipv4 = 1;
volatile const __u8  ignore_lan_ipv6 = 1;
volatile const __u8  track_lan = 0;

#define SOCK_WAN    0
#define SOCK_LAN    1
#define SOCK_IGNORE 2

#define PROTO_TCP 6
#define PROTO_UDP 17

struct traffic_key_t {
	__u32 tgid;
	__u32 ifindex;
	__u8  is_lan;
	__u8  proto;
	__u8  pad[2];
	__u8  comm[16];
};

struct traffic_val_t {
	__u64 rx_bytes;
	__u64 tx_bytes;
};

struct {
	__uint(type, BPF_MAP_TYPE_PERCPU_HASH);
	__uint(max_entries, 4096);
	__type(key, struct traffic_key_t);
	__type(value, struct traffic_val_t);
} traffic_stats SEC(".maps");

struct diag_stats_t {
	__u64 map_full_drops;
};

struct {
	__uint(type, BPF_MAP_TYPE_PERCPU_ARRAY);
	__uint(max_entries, 1);
	__type(key, __u32);
	__type(value, struct diag_stats_t);
} diag_stats SEC(".maps");

static __always_inline __u8 classify_ipv4(__be32 addr_be) {
	__u32 ip = bpf_ntohl(addr_be);
	if (ip == 0) {
		return SOCK_WAN;
	}
	if (ignore_loopback && (ip >> 24) == 127) {
		return SOCK_IGNORE;
	}
	bool is_lan = (ip >> 24) == 10 ||
		(ip & 0xFFF00000) == 0xAC100000 || // 172.16.0.0/12
		(ip >> 16) == 0xC0A8 ||            // 192.168.0.0/16
		(ip >> 16) == 0xA9FE ||            // 169.254.0.0/16
		(ip >> 28) == 14 ||                // 224.0.0.0/4 (Multicast)
		ip == 0xFFFFFFFF;                  // 255.255.255.255 (Broadcast)
	if (is_lan) {
		if (track_lan) {
			return SOCK_LAN;
		}
		if (ignore_lan_ipv4) {
			return SOCK_IGNORE;
		}
	}
	return SOCK_WAN;
}

static __always_inline bool is_ipv4_mapped_v6(const struct in6_addr *addr6) {
	return addr6->in6_u.u6_addr32[0] == 0 &&
		addr6->in6_u.u6_addr32[1] == 0 &&
		addr6->in6_u.u6_addr32[2] == bpf_htonl(0x0000ffff);
}

static __always_inline __u8 classify_ipv6(const struct in6_addr *addr6) {
	__be32 w0 = addr6->in6_u.u6_addr32[0];
	__be32 w1 = addr6->in6_u.u6_addr32[1];
	__be32 w2 = addr6->in6_u.u6_addr32[2];
	__be32 w3 = addr6->in6_u.u6_addr32[3];

	// IPv4-mapped IPv6 ::ffff:0:0/96
	if (w0 == 0 && w1 == 0 && w2 == bpf_htonl(0x0000ffff)) {
		return classify_ipv4(w3);
	}

	// ::1 loopback
	if (ignore_loopback && w0 == 0 && w1 == 0 && w2 == 0 && w3 == bpf_htonl(1)) {
		return SOCK_IGNORE;
	}

	__u8 b0 = ((__u8 *)&w0)[0];
	__u8 b1 = ((__u8 *)&w0)[1];
	bool is_lan = ((b0 & 0xFE) == 0xFC) ||                 // fc00::/7 (ULA)
		(b0 == 0xFE && (b1 & 0xC0) == 0x80) ||             // fe80::/10 (Link-Local)
		(b0 == 0xFF);                                      // ff00::/8 (Multicast)
	if (is_lan) {
		if (track_lan) {
			return SOCK_LAN;
		}
		if (ignore_lan_ipv6) {
			return SOCK_IGNORE;
		}
	}
	return SOCK_WAN;
}

static __always_inline __u8 classify_skb_src(struct sk_buff *skb) {
	void *head = BPF_CORE_READ(skb, head);
	__u16 net_hdr = BPF_CORE_READ(skb, network_header);
	if (head == NULL || net_hdr == (__u16)~0U) {
		return SOCK_WAN;
	}
	__u8 ver_ihl = 0;
	if (bpf_probe_read_kernel(&ver_ihl, sizeof(ver_ihl), head + net_hdr) < 0) {
		return SOCK_WAN;
	}
	__u8 ver = ver_ihl >> 4;
	if (ver == 4) {
		struct iphdr iph = {};
		if (bpf_probe_read_kernel(&iph, sizeof(iph), head + net_hdr) == 0) {
			return classify_ipv4(iph.saddr);
		}
	} else if (ver == 6) {
		struct ipv6hdr ip6h = {};
		if (bpf_probe_read_kernel(&ip6h, sizeof(ip6h), head + net_hdr) == 0) {
			return classify_ipv6(&ip6h.saddr);
		}
	}
	return SOCK_WAN;
}

static __always_inline __u8 classify_sock(struct sock *sk, struct sk_buff *skb, struct msghdr *msg) {
	__u16 family = BPF_CORE_READ(sk, __sk_common.skc_family);

	if (family == AF_INET) {
		__be32 daddr = BPF_CORE_READ(sk, __sk_common.skc_daddr);
		if (daddr == 0 && msg != NULL) {
			void *name = BPF_CORE_READ(msg, msg_name);
			int namelen = BPF_CORE_READ(msg, msg_namelen);
			if (name != NULL && namelen >= (int)sizeof(struct sockaddr_in)) {
				struct sockaddr_in sin = {};
				if (bpf_probe_read_kernel(&sin, sizeof(sin), name) == 0 && sin.sin_family == AF_INET) {
					daddr = sin.sin_addr.s_addr;
				}
			}
		}
		if (daddr == 0 && skb != NULL) {
			return classify_skb_src(skb);
		}
		return classify_ipv4(daddr);
	}

	if (family == AF_INET6) {
		struct in6_addr daddr6 = BPF_CORE_READ(sk, __sk_common.skc_v6_daddr);
		// Check if v6_daddr is all zeros (unconnected UDP) and msg_name or skb is provided
		if (daddr6.in6_u.u6_addr32[0] == 0 && daddr6.in6_u.u6_addr32[1] == 0 &&
		    daddr6.in6_u.u6_addr32[2] == 0 && daddr6.in6_u.u6_addr32[3] == 0) {
			if (msg != NULL) {
				void *name = BPF_CORE_READ(msg, msg_name);
				int namelen = BPF_CORE_READ(msg, msg_namelen);
				if (name != NULL && namelen >= (int)sizeof(struct sockaddr_in6)) {
					struct sockaddr_in6 sin6 = {};
					if (bpf_probe_read_kernel(&sin6, sizeof(sin6), name) == 0 && sin6.sin6_family == AF_INET6) {
						return classify_ipv6(&sin6.sin6_addr);
					}
				}
			}
			if (skb != NULL) {
				return classify_skb_src(skb);
			}
		}
		return classify_ipv6(&daddr6);
	}

	return SOCK_IGNORE;
}

static __always_inline __u32 resolve_ifindex(struct sock *sk, struct sk_buff *skb) {
	if (skb != NULL) {
		int skb_iif = BPF_CORE_READ(skb, skb_iif);
		if (skb_iif > 0) {
			return (__u32)skb_iif;
		}
		struct net_device *skb_dev = BPF_CORE_READ(skb, dev);
		if (skb_dev != NULL) {
			int idx = BPF_CORE_READ(skb_dev, ifindex);
			if (idx > 0) {
				return (__u32)idx;
			}
		}
	}

	int bound_if = BPF_CORE_READ(sk, __sk_common.skc_bound_dev_if);
	if (bound_if > 0) {
		return (__u32)bound_if;
	}

	struct dst_entry *dst = BPF_CORE_READ(sk, sk_dst_cache);
	if (dst != NULL) {
		struct net_device *dev = BPF_CORE_READ(dst, dev);
		if (dev != NULL) {
			int idx = BPF_CORE_READ(dev, ifindex);
			if (idx > 0) {
				return (__u32)idx;
			}
		}
	}
	return 0;
}

static __always_inline void record_traffic(struct sock *sk, struct sk_buff *skb, struct msghdr *msg, __u64 bytes, bool is_tx, __u8 proto) {
	if (bytes == 0 || sk == NULL) {
		return;
	}
	__u8 sock_class = classify_sock(sk, skb, msg);
	if (sock_class == SOCK_IGNORE) {
		return;
	}

	__u32 ifidx = resolve_ifindex(sk, skb);
	if (target_ifindex != 0 && ifidx != target_ifindex) {
		return;
	}

	struct traffic_key_t key = {};
	key.tgid = (__u32)(bpf_get_current_pid_tgid() >> 32);
	key.ifindex = ifidx;
	key.is_lan = (sock_class == SOCK_LAN) ? 1 : 0;
	key.proto = proto;

	struct task_struct *task = (struct task_struct *)bpf_get_current_task_btf();
	struct task_struct *leader = BPF_CORE_READ(task, group_leader);
	if (leader != NULL) {
		BPF_CORE_READ_STR_INTO(&key.comm, leader, comm);
	} else {
		bpf_get_current_comm(&key.comm, sizeof(key.comm));
	}

	struct traffic_val_t *val = bpf_map_lookup_elem(&traffic_stats, &key);
	if (val != NULL) {
		if (is_tx) {
			val->tx_bytes += bytes;
		} else {
			val->rx_bytes += bytes;
		}
		return;
	}

	struct traffic_val_t init = {};
	if (is_tx) {
		init.tx_bytes = bytes;
	} else {
		init.rx_bytes = bytes;
	}
	long err = bpf_map_update_elem(&traffic_stats, &key, &init, BPF_NOEXIST);
	if (err < 0) {
		if (err == -17 /* -EEXIST: concurrent insert on another CPU */) {
			val = bpf_map_lookup_elem(&traffic_stats, &key);
			if (val != NULL) {
				if (is_tx) {
					val->tx_bytes += bytes;
				} else {
					val->rx_bytes += bytes;
				}
				return;
			}
		}
		__u32 diag_key = 0;
		struct diag_stats_t *diag = bpf_map_lookup_elem(&diag_stats, &diag_key);
		if (diag != NULL) {
			diag->map_full_drops += 1;
		}
	}
}

SEC("fexit/tcp_sendmsg")
int BPF_PROG(fexit_tcp_sendmsg, struct sock *sk, struct msghdr *msg, size_t size, int ret) {
	if (ret > 0) {
		record_traffic(sk, NULL, msg, (__u64)ret, true, PROTO_TCP);
	}
	return 0;
}

SEC("fentry/tcp_cleanup_rbuf")
int BPF_PROG(fentry_tcp_cleanup_rbuf, struct sock *sk, int copied) {
	if (copied > 0) {
		record_traffic(sk, NULL, NULL, (__u64)copied, false, PROTO_TCP);
	}
	return 0;
}

SEC("fexit/udp_sendmsg")
int BPF_PROG(fexit_udp_sendmsg, struct sock *sk, struct msghdr *msg, size_t len, int ret) {
	if (ret > 0) {
		record_traffic(sk, NULL, msg, (__u64)ret, true, PROTO_UDP);
	}
	return 0;
}

SEC("fexit/udpv6_sendmsg")
int BPF_PROG(fexit_udpv6_sendmsg, struct sock *sk, struct msghdr *msg, size_t len, int ret) {
	if (ret > 0 && sk != NULL) {
		// udpv6_sendmsg delegates IPv4-mapped IPv6 (::ffff:0:0/96) to udp_sendmsg;
		// skip here so fexit/udp_sendmsg records it once without 2x counting.
		struct in6_addr daddr6 = BPF_CORE_READ(sk, __sk_common.skc_v6_daddr);
		if (daddr6.in6_u.u6_addr32[0] == 0 && daddr6.in6_u.u6_addr32[1] == 0 &&
		    daddr6.in6_u.u6_addr32[2] == 0 && daddr6.in6_u.u6_addr32[3] == 0 && msg != NULL) {
			void *name = BPF_CORE_READ(msg, msg_name);
			int namelen = BPF_CORE_READ(msg, msg_namelen);
			if (name != NULL && namelen >= (int)sizeof(struct sockaddr_in6)) {
				struct sockaddr_in6 sin6 = {};
				if (bpf_probe_read_kernel(&sin6, sizeof(sin6), name) == 0 && sin6.sin6_family == AF_INET6) {
					daddr6 = sin6.sin6_addr;
				}
			}
		}
		if (is_ipv4_mapped_v6(&daddr6)) {
			return 0;
		}
		record_traffic(sk, NULL, msg, (__u64)ret, true, PROTO_UDP);
	}
	return 0;
}

SEC("fentry/skb_consume_udp")
int BPF_PROG(fentry_skb_consume_udp, struct sock *sk, struct sk_buff *skb, int len) {
	if (len > 0) {
		record_traffic(sk, skb, NULL, (__u64)len, false, PROTO_UDP);
	}
	return 0;
}
