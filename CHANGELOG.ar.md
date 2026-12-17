# سجل التغييرات (Changelog)

**العربية** | [English](CHANGELOG.md)

يوثّق هذا الملف أبرز التغييرات والإضافات في مشروع `netlog`.

## [قيد التطوير — Unreleased]

### المضاف
- **جلسات تشغيل الجهاز (`Schema v7`):** إضافة جدول `boot_sessions` وربط `session_id` في `traffic_hourly` و`netlogd`، وإضافة الأمر `netlog sessions [offset]` والعلم `--boot` / `-B` في `report` و`app`.
- **الاستعلام الزمني المتقدم (`--by`, `--last`, `--period`):** إضافة `QueryTimeline` (`--by hour|day|week|month`)، وتوسيع `--last` (`h`, `d`, `w`, `mo`, `y` مع حد أدنى `1h`)، وإضافة `--period` (`today`, `yesterday`, `week`, `last-week`, `month`, `last-month`, `year`, `all`, `boot`)، ودعم `--from` بمفرده.
- **لوحة `netlog top` التفاعلية:** لوحة طرفية بدون وميض مع رسوم Sparkline واختصارات لوحة المفاتيح (`s`, `p`, `w`, `Space`, `r`, `q`).
- **قناة IPC والتشخيص:** إضافة `/run/netlog/netlogd.sock`، وأوامر `status` و`doctor` و`completion`، ودعم `systemd` `Type=notify` (`sd_notify`)، وعدادات النواة `diag_stats`.
- **تفصيل LAN والبروتوكول وتجميع التطبيقات:** تفعيل `track_lan = true` و`--scope all` والألوان افتراضياً، وتفصيل `tcp`/`udp` والواجهات (`-i`)، وتجميع التطبيقات متعددة العمليات.

### الإصلاحات والتحسينات
- استبدال التفريغ اليدوي بـ `BatchLookupAndDelete` الذرّي، وتقييد كاش `ProcResolver` بـ `(tgid, comm)`.
- وضع سقف أمان لمخزن الذاكرة (`8192` مدخلاً) وعملاء البث اللحظي (`32`).
- معالجة تكرار `::ffff:0:0/96` في `udpv6_sendmsg` وتحسين تصنيف حزم UDP غير المتصلة في النواة.
- تقوية ملفات التغليف `netlogd.service` وسكربتات التثبيت.

## [v1.0.0] - 2026-12-08

### المضاف
- الإصدار الأول: جامع eBPF CO-RE (`netlogd`)، تخزين SQLite WAL، أوامر `today` و`report` و`app` و`version`، وحزم systemd.
