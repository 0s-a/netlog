# سجل التغييرات (Changelog)

**العربية** | [English](CHANGELOG.md)

يوثّق هذا الملف أبرز التغييرات والإضافات في مشروع `netlog`.

## [v2.0.0] - 2026-12-17

### تغييرات كاسرة (Breaking Changes)
- **علم `-b`:** تخصيص `-b` لـ `--boot` بدلاً من `--bytes` (تبقى `--bytes` متاحة بالاسم الكامل).
- **مخرجات `CSV`:** إضافة عمود `proto` إلى ملخصات `today`/`report`/`boot` (`app,proto,rx_bytes,tx_bytes,total_bytes`).
- **القيم الافتراضية:** افتراضي `netlog report` أصبح `today` (بدلاً من `7d`)، و`--scope` أصبح `all` (بدلاً من `wan`)، وتفعيل `track_lan = true` افتراضياً.
- **خدمة Systemd:** التحويل من `Type=simple` إلى `Type=notify` (`sd_notify`).

### المضاف
- **توحيد الأوامر والاختصارات:** إضافة الاختصارات `t` (`top`)، `r` (`report`)، `a` (`app`)، `b` (`boot`/`sessions`)، و`st` (`status`)، والمعامل الموضعي `[when]`، و`--by h/d/w/m`، مع إبقاء الأعلام القديمة مخفية للتوافق الخلفي.
- **جلسات تشغيل الجهاز (`Schema v7`):** إضافة جدول `boot_sessions` وربط `session_id` في `traffic_hourly` و`netlogd`، وأمر `netlog boot [offset]` (`-l` للقائمة)، وعلم `-b`/`--boot` في `top` و`report` و`app`.
- **الاستعلام الزمني المتقدم:** إضافة `QueryTimeline` (`--by hour|day|week|month`)، وتوسيع `--last` (`h`, `d`, `w`, `mo`, `y` بحد أدنى `1h`)، ودعم بداية الوحدات (`hour`, `today`, `yesterday`, `week`, `month`, `year`, `boot`, `session`, `2026-W51`, `2026-12`, `2026-12-17 14`).
- **لوحة `netlog top` التفاعلية:** لوحة بدون وميض مع عمود `PROTO`، والبحث `/`، والتنقل `↑`/`↓` + `Enter` للتفاصيل، والتبديل `t` (Live/Boot)، و`i` (الواجهة)، و`u` (`B/s`↔`bps`)، و`z` (إخفاء الخامل)، و`?` (المساعدة)، ومقياس Sparkline، و`SIGWINCH`.
- **المخططات والجداول والبروتوكولات:** إضافة عمود `PROTO` (`tcp`, `udp`, `tcp/udp`)، وأشرطة فرعية الدقة (`▏▎▍▌▋▊▉█`)، ومحاذاة الأرقام لليمين، وتلوين الأوامر.
- **قناة IPC والتشخيص والأدلة:** إضافة `/run/netlog/netlogd.sock`، وأوامر `status` و`doctor` و`completion`، وعدادات `diag_stats`، وأدلة الاستخدام بصيغة PDF بالعربية والإنجليزية.

### الإصلاحات والتحسينات
- استخدام `BatchLookupAndDelete` الذرّي، وتقييد كاش `ProcResolver` بـ `(tgid, comm)` مع تجميع التطبيقات متعددة العمليات (`group_apps`).
- التحقق المسبق من الأعلام والوقت قبل فتح قاعدة SQLite.
- وضع سقف لمخزن الذاكرة (`8192`) وعملاء البث اللحظي (`32`)، ومعالجة `::ffff:0:0/96` وUDP غير المتصل في النواة.
- تقوية ملفات التغليف `netlogd.service` وسكربتات التثبيت.

## [v1.0.1] - 2026-12-08

### المضاف
- تغليف الإصدار لعدة معماريات (`.deb`, `.rpm`, `.tar.gz`, `SHA256SUMS`) لـ `amd64` و`arm64`.

## [v1.0.0] - 2026-12-08

### المضاف
- الإصدار الأول: جامع eBPF CO-RE (`netlogd`)، تخزين SQLite WAL، أوامر `today` و`report` و`app` و`version`، وحزم systemd.
