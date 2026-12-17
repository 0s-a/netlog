# سجل التغييرات (Changelog)

توثّق هذه الصفحة أبرز التغييرات في مشروع `netlog`.

## [v1.0.0] - 2026-12-08

### الإضافات (Added)
- **جامع البيانات eBPF CO-RE (`netlogd`):** تتبع بايتات الاستقبال والإرسال لـ TCP وUDP لكل تطبيق عبر خطافات المقابس `fentry`/`fexit` (`tcp_sendmsg`، `tcp_cleanup_rbuf`، `udp_sendmsg`، `udpv6_sendmsg`، `skb_consume_udp`) باستخدام `BPF_MAP_TYPE_PERCPU_HASH`.
- **التصفية الذكية:** تصفية في مساحة النواة والمستخدم لحركة Loopback (`127.0.0.0/8`، `::1`)، وشبكات LAN لـ IPv4 (RFC1918/Link-Local) وIPv6 (ULA/Link-Local)، وتحديد واجهة شبكة معينة، واستثناء `excluded_apps`.
- **حل أسماء العمليات:** التقاط `tgid` و`group_leader->comm` في النواة وحل المسار التنفيذي الكامل عبر `/proc/<tgid>/exe` مع ذاكرة تخزين مؤقت مقيدة بـ TTL.
- **تخزين SQLite (`WAL`):** مخزن `modernc.org/sqlite` بدون CGO مع ترحيلات تلقائية (`traffic_hourly` و`traffic_daily` بنمط `WITHOUT ROWID`)، وإدراج دفعي، وتفريغ عند الإغلاق الآمن، وتنظيف السجلات القديمة.
- **أداة سطر الأوامر (`netlog`):** إضافة أوامر `today` و`report` (`--days`, `--month`, `--from`/`--to`) و`app` (`--by hour|day`) و`version` مع دعم `--json` و`--csv` و`--bytes` و`--limit`.
- **تغليف systemd:** إضافة ملف خدمة محصّن `netlogd.service` (`CAP_BPF`, `CAP_PERFMON`, `CAP_DAC_READ_SEARCH`, `ProtectSystem=strict`, `NoNewPrivileges=true`) و`netlog.sysusers` و`netlog.tmpfiles` و`config.toml.example`.

### القياسات والدقة المتحققة
- دقة القياس الحي على النواة ضمن هامش **0.25%** مقارنة بعدادات `/sys/class/net/lo/statistics/`.
- استعلام تقرير سنة كاملة (50 تطبيقاً × 8,760 ساعة) يكتمل خلال **~24.7ms** (أقل من هدف 200ms).
- استهلاك المعالج للخدمة الخلفية على النظام الحي يقارب **~0.14%**.
