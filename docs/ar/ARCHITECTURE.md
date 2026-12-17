# معمارية `netlog`

**العربية** | [English](../en/ARCHITECTURE.md)

أداة **`netlog`** هي مراقب خفيف لاستهلاك الشبكة لكل تطبيق على لينكس، مبني على مجسّات eBPF في النواة، وخدمة Go خفيفة (`netlogd`)، وقاعدة بيانات SQLite WAL، وواجهة أوامر وطرفية (`netlog`) بدون مكتبات واجهة ثقيلة.

```
نواة لينكس (eBPF kprobes)
   │  tcp_sendmsg, tcp_cleanup_rbuf, udp_sendmsg, udpv6_sendmsg, skb_consume_udp
   ▼
PERCPU_HASH (traffic_stats, 4096) + PERCPU_ARRAY (diag_stats)
   │  BatchLookupAndDelete (تفريغ كل 60ث، أو 1ث عند اتصال `netlog top`)
   ▼
netlogd (خدمة Go، بصمة ذاكرة ~8–10 MiB)
   ├─► ProcResolver: كاش (tgid, comm) + /proc/<tgid>/exe + تجميع التطبيقات
   ├─► BootSessionManager: /proc/sys/kernel/random/boot_id + unix.Sysinfo
   ├─► SQLite WAL (v7): traffic_hourly, traffic_daily, boot_sessions
   └─► Unix Socket (/run/netlog/netlogd.sock، صلاحيات 0660 root:netlog)
          ▲
          │  /status, /live (NDJSON)
          ▼
netlog CLI & TUI (قراءة فقط من SQLite + IPC)
```

---

## 1. طبقة النواة (`bpf/netlog.bpf.c`)

- **نقاط الربط (CO-RE kprobes):**
  - `tcp_sendmsg` و`tcp_cleanup_rbuf` (لـ TCP إرسال/استقبال)
  - `udp_sendmsg` و`udpv6_sendmsg` و`skb_consume_udp` (لـ UDP إرسال/استقبال، بما في ذلك المقابس غير المتصلة ومنع تكرار عناوين IPv4-mapped IPv6 `::ffff:0:0/96`)
- **الخرائط والمفتاح (`struct traffic_key_t` بحجم 28 بايت):**
  - `tgid`، `ifindex`، `is_lan`، `proto` (`6`=TCP / `17`=UDP)، `pad[2]`، `comm[16]`.
  - `traffic_stats` من نوع `BPF_MAP_TYPE_PERCPU_HASH` (`max_entries = 4096`).
  - `diag_stats` (`BPF_MAP_TYPE_PERCPU_ARRAY`) لتسجيل `map_full_drops`.
- **التصنيف:** يتم تجاهل Loopback (`127.0.0.0/8`، `::1`) افتراضياً، وتوسيم حركة LAN (`is_lan = 1`) عند تفعيل `track_lan = true` (الافتراضي).

---

## 2. الـ Daemon (`cmd/netlogd`) والـ Collector (`internal/collector`)

- **تفريغ ذرّي بدون فقدان:** عبر `BatchLookupAndDelete` في استدعاء نظام واحد.
- **تحديد التطبيقات وتجميعها:** كاش `(tgid, comm)` لمنع أخطاء إعادة استخدام `tgid`، مع قراءة `/proc/<tgid>/exe` وتوحيد العمليات الفرعية للمتصفحات وتطبيقات Electron (`group_apps = true`).
- **جلسات تشغيل الجهاز:** عند الإقلاع يقرأ `netlogd` معرّف `/proc/sys/kernel/random/boot_id` وزمن الإقلاع من `unix.Sysinfo`، ويُنشئ أو يعيد استخدام `session_id` في `boot_sessions`، ويربط كل سجل ساعي به، ويحدّث `ended_at` عند كل تفريغ وعند الإغلاق.
- **البث اللحظي الكسول:** لا يعمل مؤقت الـ 1 ثانية إلا عند وجود عميل متصل على `/live` عبر الـ Socket.
- **تكامل Systemd:** يعمل بوضع `Type=notify` (`sd_notify`) وبصلاحيات دنيا (`CAP_BPF`، `CAP_PERFMON`، `CAP_DAC_READ_SEARCH`) مع `GOGC=50` و`GOMEMLIMIT=32MiB`.

---

## 3. التخزين (`internal/storage` — المخطط v7)

- **SQLite WAL** (`modernc.org/sqlite` بدون CGO، `cache_size = -1000`):
  - `boot_sessions (id, boot_id, started_at, ended_at)`
  - `traffic_hourly (hour_ts, session_id, app_name, iface, is_lan, proto, rx_bytes, tx_bytes)`
  - `traffic_daily (day_ts, app_name, iface, is_lan, proto, rx_bytes, tx_bytes)`
- **سياسة الاحتفاظ (`PruneOlderThanWithActive`):** تحذف السجلات الأقدم من `retention_days` وجلسات الإقلاع المنتهية التي لم تعد تملك سجلات، مع استثناء الجلسة النشطة.

---

## 4. محرك الاستعلام والواجهة (`internal/report`, `cmd/netlog`)

- **الاستعلام الهجين:** يستخدم `traffic_daily` للأيام الكاملة و`traffic_hourly` للساعات الطرفية أو عند التصفية بـ `session_id`.
- **الاستعلام الزمني (`QueryTimeline`):** يجمع الاستهلاك حسب `hour` و`day` و`week` (`YYYY-Www`) و`month` (`YYYY-MM`).
- **الطرفية التفاعلية:** كشف تلقائي للـ TTY، ودعم `--no-color` و`NO_COLOR`، ولوحة `netlog top` بدون وميض باستخدام الوضع الخام عبر `golang.org/x/sys/unix`.
