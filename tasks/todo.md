# قائمة مهام التنفيذ: مشروع `netlog` (v1.0)

> المرجع: [PRD.md](file:///mnt/date/my_project/netlog/PRD.md) | [REQUIREMENTS.md](file:///mnt/date/my_project/netlog/REQUIREMENTS.md) | [SPEC.md](file:///mnt/date/my_project/netlog/SPEC.md) | [plan.md](file:///mnt/date/my_project/netlog/tasks/plan.md)

---

## Task 0: تجهيز بيئة البناء وهيكلة المستودع

**Description:** التحقق من توفر أدوات بناء Go و eBPF (`go`, `clang`, `llvm-strip`, `bpftool`) وتثبيتها أو إعدادها، ثم تهيئة `go.mod` و `Makefile` وهيكلة المجلدات وتوليد `bpf/headers/vmlinux.h` من `/sys/kernel/btf/vmlinux`.

**Acceptance criteria:**
- [x] أوامر `go version`, `clang --version`, `bpftool version` تعمل بنجاح.
- [x] وجود الملف `bpf/headers/vmlinux.h` المولّد من النواة الحالية.
- [x] وجود `go.mod` و `Makefile` بأهداف `generate`, `build`, `test`, `clean`.

**Verification:**
- [x] Tests pass: `go test ./...`
- [x] Build succeeds: `make --dry-run build`
- [x] Manual check: التحقق من حجم وصلاحية `bpf/headers/vmlinux.h` عبر `head -n 20 bpf/headers/vmlinux.h`.

**Dependencies:** None

**Files likely touched:**
- `go.mod`
- `Makefile`
- `bpf/headers/vmlinux.h`
- `packaging/config.toml.example`

**Estimated scope:** Medium (3-4 files)

---

## Task 1: حزمة الإعدادات وتصفية الشبكات المحلية (`config` & `filter`)

**Description:** تنفيذ قراءة وتحقق ملف `/etc/netlog/config.toml` بالقيم الافتراضية الآمنة، وبناء منطق تصفية عناوين الشبكة (Loopback و IPv4 RFC1918/Link-Local و IPv6 ULA/Link-Local) ليُستخدم لاحقاً في التحقق والمواءمة مع منطق التصفية داخل eBPF.

**Acceptance criteria:**
- [x] تحميل `config.toml` مع استخدام القيم الافتراضية عند غياب الحقول الاختيارية (مثل `flush_interval_sec = 60`, `retention_days = 180`).
- [x] رفض القيم الخاطئة (مثل `flush_interval_sec <= 0` أو مسار قاعدة فارغ) برسالة خطأ واضحة.
- [x] دالة `ShouldIgnoreIP(ip netip.Addr, cfg NetworkConfig) bool` تميز بدقة بين `127.0.0.0/8`, `::1`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`, `169.254.0.0/16`, `fc00::/7`, `fe80::/10` وعناوين الإنترنت العامة.

**Verification:**
- [x] Tests pass: `go test -v ./internal/config/... ./internal/filter/...`
- [x] Build succeeds: `go build ./internal/...`
- [x] Manual check: التحقق من جدول حالات الاختبار لعناوين IPv4/IPv6 الحدودية (مثل `172.15.255.255` مقابل `172.16.0.1`).

**Dependencies:** Task 0

**Files likely touched:**
- `internal/config/config.go`
- `internal/config/config_test.go`
- `internal/filter/ip.go`
- `internal/filter/ip_test.go`

**Estimated scope:** Medium (4 files)

---

## Task 2 (Spike): نموذج أولي لبرنامج eBPF CO-RE والتحقق من النواة

**Description:** كتابة برنامج `bpf/netlog.bpf.c` وتوليد روابط Go عبر `bpf2go` للتحقق من قبول eBPF Verifier لخطافات TCP/UDP (`fentry`/`fexit`)، والتحقق من استخراج `tgid`, `group_leader->comm`, وتصفية IPv4/IPv6 والواجهة (`ifindex`) داخل النواة.

**Acceptance criteria:**
- [ ] ترجمة `bpf/netlog.bpf.c` وتوليد ملفات `bpf2go` بدون تحذيرات أو أخطاء.
- [ ] تحميل البرنامج وإلحاقه بنجاح على النواة الحالية باستخدام اختبار تكامل مخصص.
- [ ] التحقق عملياً من دقة استخراج `ifindex` وتجاهل `127.0.0.1` وحساب بايتات TCP و UDP.

**Verification:**
- [ ] Tests pass: `sudo go test -v -tags=integration ./bpf/...`
- [ ] Build succeeds: `make generate`
- [ ] Manual check: تشغيل طلب `curl` على `127.0.0.1` وطلب خارجي ومراقبة ظهور الأخير فقط في خريطة `PERCPU_HASH`.

**Dependencies:** Task 0

**Files likely touched:**
- `bpf/netlog.bpf.c`
- `bpf/gen.go`
- `bpf/ebpf_integration_test.go`

**Estimated scope:** Medium (3 files)

---

## Checkpoint 1: After Tasks 0-2 (Foundation & Risk Verification)
- [ ] أدوات البناء جاهزة و`make generate` ينجح.
- [ ] برنامج eBPF يمر من Verifier ويسجل TCP/UDP و`ifindex` و`comm` بدقة.
- [ ] اختبارات `config` و `filter` تمر بنجاح.
- [ ] مراجعة نتائج Spike مع المستخدم قبل التوسع في بقية الطبقات.

---

## Task 3: طبقة التخزين في SQLite و WAL و Migrations

**Description:** بناء حزمة `internal/storage` باستخدام `modernc.org/sqlite` بدون CGO، مع تهيئة وضع `WAL`، وإنشاء جدول `traffic_hourly` (`WITHOUT ROWID`)، وجدول `schema_migrations`، ودوال الإدخال التراكمي (`UpsertBatch`).

**Acceptance criteria:**
- [ ] فتح القاعدة يفعّل `journal_mode=WAL` و `synchronous=NORMAL` و `busy_timeout=5000`.
- [ ] تطبيق الـ Migration الأولى تلقائياً عند قاعدة جديدة، وتخطيها عند قاعدة محدّثة.
- [ ] استدعاء `UpsertBatch` مرتين لنفس `(hour_ts, app_name)` يجمع قيم `rx_bytes` و `tx_bytes` دون استبدالها.

**Verification:**
- [ ] Tests pass: `go test -v ./internal/storage/...`
- [ ] Build succeeds: `CGO_ENABLED=0 go build ./internal/storage/...`
- [ ] Manual check: فحص المخطط الناتج في قاعدة مؤقتة عبر `sqlite3 <db> ".schema"`.

**Dependencies:** Task 0

**Files likely touched:**
- `internal/storage/sqlite.go`
- `internal/storage/migrations.go`
- `internal/storage/sqlite_test.go`

**Estimated scope:** Medium (3 files)

---

## Task 4: محرك تجميع eBPF وحل أسماء التطبيقات (`internal/collector`)

**Description:** بناء طبقة Go فوق روابط `bpf2go` لقراءة خرائط `PERCPU_HASH` بشكل دوري وتصفيرها ذرياً، وحقن إعدادات التصفية (Loopback/LAN/Interface) في متغيرات `.rodata` الخاصة بـ eBPF، مع حل اسم التطبيق عبر `/proc/<tgid>/exe` و LRU Cache والاعتماد على `comm` للعمليات المنتهية.

**Acceptance criteria:**
- [ ] تجميع قيم كل الأنوية (`PERCPU`) لكل مفتاح وحذف المفتاح من الخريطة دون فقدان بايتات بين القراءات.
- [ ] تطبيق قائمة `excluded_apps` قبل إرجاع الدفعة.
- [ ] حل اسم التنفيذي من `/proc/<tgid>/exe` عند وجود العملية، والرجوع إلى `comm` عند انتهائها.

**Verification:**
- [ ] Tests pass: `go test -race -v ./internal/collector/...`
- [ ] Build succeeds: `go build ./internal/collector/...`
- [ ] Manual check: اختبار وحدة بـ Mock Map + اختبار `/proc/self/exe` على العملية الحالية.

**Dependencies:** Task 1, Task 2

**Files likely touched:**
- `internal/collector/collector.go`
- `internal/collector/proc_resolver.go`
- `internal/collector/proc_resolver_test.go`
- `internal/collector/collector_test.go`

**Estimated scope:** Medium (4 files)

---

## Task 5: سياسة الاحتفاظ بالبيانات واختبارات التزامن

**Description:** إضافة دالة `PruneOlderThan(cutoff time.Time)` في `internal/storage` لحذف السجلات الأقدم من `retention_days`، وإضافة اختبارات التزامن التي تحاكي قراءة متزامنة مع كتابة مستمرة تحت `WAL`، مع التحقق من نمط فتح القاعدة للقراءة فقط.

**Acceptance criteria:**
- [x] حذف جميع الصفوف ذات `hour_ts < cutoffUnix` مع إبقاء السجلات الأحدث سليمة.
- [x] تشغيل قارئ متزامن (`OpenReadOnly`) أثناء تنفيذ 100 عملية `UpsertBatch` متتالية دون أخطاء `SQLITE_BUSY` أو `database is locked`.
- [x] إرجاع عدد الصفوف المحذوفة بدقة للتسجيل في السجلات (Logs).

**Verification:**
- [x] Tests pass: `go test -race -v ./internal/storage/...`
- [x] Build succeeds: `go build ./internal/storage/...`
- [ ] Manual check: التحقق من سلوك القراءة فقط تحت مستخدم/مجموعة غير مالكة (إن أمكن) لتأكيد حل `-shm`.

**Dependencies:** Task 3

**Files likely touched:**
- `internal/storage/retention.go`
- `internal/storage/retention_test.go`

**Estimated scope:** Small (2 files)

---

## Checkpoint 2: After Tasks 3-5 (Data & Collector Layer Verified)
- [ ] جميع اختبارات `storage` و `collector` تمر مع `-race`.
- [ ] آلية الـ `WAL` والـ `Retention` والـ `Batch Upsert` محققة بالكامل.

---

## Task 6: بناء الخدمة الخلفية `cmd/netlogd`

**Description:** ربط `config`, `collector`, و `storage` داخل `cmd/netlogd/main.go` لتشغيل حلقة التجميع الدورية (`flush_interval_sec`)، ومؤقت التنظيف اليومي (`retention_days`)، ومعالجة إشارات `SIGTERM`/`SIGINT` لتفريغ آخر دفعة بأمان قبل الإغلاق.

**Acceptance criteria:**
- [ ] عند بدء التشغيل: تحميل الإعدادات، تهيئة القاعدة، تحميل برامج eBPF، وبدء مؤقت التفريغ.
- [ ] عند استقبال `SIGINT` أو `SIGTERM`: تفريغ البيانات المتبقية في خرائط eBPF إلى SQLite قبل الخروج بكود `0`.
- [ ] دعم علم `--config` لتمرير مسار ملف إعدادات مخصص أثناء التطوير والاختبار.

**Verification:**
- [ ] Tests pass: `go test -race ./cmd/netlogd/...`
- [ ] Build succeeds: `CGO_ENABLED=0 go build -o bin/netlogd ./cmd/netlogd`
- [ ] Manual check: تشغيل `sudo ./bin/netlogd --config ...` مع `curl` ثم إرسال `SIGTERM` والتحقق من حفظ البيانات في SQLite.

**Dependencies:** Task 1, Task 4, Task 5

**Files likely touched:**
- `cmd/netlogd/main.go`
- `cmd/netlogd/daemon.go`
- `cmd/netlogd/daemon_test.go`

**Estimated scope:** Medium (3 files)

---

## Checkpoint 3: After Task 6 (Daemon End-to-End)
- [ ] خدمة `netlogd` تعمل باستقرار وتفرغ بيانات الشبكة الفعلية إلى SQLite وتغلق بأمان.

---

## Task 7: محرك استعلامات التقارير وتنسيق الوحدات (`internal/report`)

**Description:** بناء طبقة الاستعلام والعرض في `internal/report` لدعم تقارير اليوم (`Today`)، والنطاقات التاريخية (`Range` بالـ days/month/from-to)، وتفاصيل تطبيق محدد (`AppTimeline` بالساعة أو اليوم)، مع تنسيق البايتات تلقائياً (`B, KB, MB, GB` أو خام `--bytes`).

**Acceptance criteria:**
- [ ] حساب حدود "اليوم" و`--month YYYY-MM` و`--from`/`--to` وفق التوقيت المحلي وتحويلها لـ UTC `hour_ts`.
- [ ] فرز النتائج تنازلياً حسب `rx_bytes + tx_bytes`.
- [ ] دالة `FormatBytes` تحول القيم بدقة مع دعم `--bytes`، ومحول `JSON` و `CSV` ينتجان بنية ثابتة ومتوافقة مع العقد في `SPEC.md`.

**Verification:**
- [ ] Tests pass: `go test -v ./internal/report/...`
- [ ] Build succeeds: `go build ./internal/report/...`
- [ ] Manual check: اختبار حدود منتصف الليل والتوقيت المحلي باستخدام بيانات اختبارية ثابتة.

**Dependencies:** Task 3

**Files likely touched:**
- `internal/report/query.go`
- `internal/report/format.go`
- `internal/report/query_test.go`
- `internal/report/format_test.go`

**Estimated scope:** Medium (4 files)

---

## Task 8: واجهة الأوامر `netlog today` و `netlog report`

**Description:** إنشاء `cmd/netlog` وتنفيذ الأوامر الفرعية `today` و `report` مع دعم الأعلام `--days`, `--month`, `--from`, `--to`, `--bytes`, `--limit`, `--config` وعرض جدول مرتب ومقروء في الطرفية.

**Acceptance criteria:**
- [ ] أمر `netlog today` يعرض استهلاك اليوم مرتباً تنازلياً مع صف الإجمالي.
- [ ] أمر `netlog report` يتحقق من عدم تعارض الأعلام (مثل `--days` مع `--month` في آن واحد) ويعرض خطأً واضحاً عند صيغة تاريخ غير صالحة.
- [ ] عند عدم وجود بيانات في الفترة المحددة، يخرج بكود `0` ويعرض رسالة واضحة (أو JSON/CSV فارغ صالح).

**Verification:**
- [ ] Tests pass: `go test -v ./cmd/netlog/...`
- [ ] Build succeeds: `CGO_ENABLED=0 go build -o bin/netlog ./cmd/netlog`
- [ ] Manual check: تشغيل `./bin/netlog today` و `./bin/netlog report --days 7` على قاعدة البيانات المولدة في Checkpoint 3.

**Dependencies:** Task 1, Task 7

**Files likely touched:**
- `cmd/netlog/main.go`
- `cmd/netlog/cmd_report.go`
- `cmd/netlog/cmd_report_test.go`

**Estimated scope:** Medium (3 files)

---

## Task 9: أمر `netlog app <name>` وتصدير `--json` و `--csv`

**Description:** إضافة الأمر الفرعي `netlog app <name>` لعرض التوزيع الزمني لاستهلاك تطبيق محدد (`--by hour|day`) وإضافة دعم `--json` و `--csv` و `version` عبر جميع أوامر التقارير.

**Acceptance criteria:**
- [ ] `netlog app firefox --by day` يعرض السجل اليومي للتطبيق، و `--by hour` يعرض السجل الساعي.
- [ ] تفعيل `--json` أو `--csv` في `today`, `report`, و `app` يطبع مخرجات صالحة برمجياً خالية من أي نصوص أو زخارف جدولية إضافية (صالح لـ `jq`).
- [ ] رفض تفعيل `--json` و `--csv` معاً برسالة خطأ واضحة وكود خروج غير صفري.

**Verification:**
- [ ] Tests pass: `go test -v ./cmd/netlog/...`
- [ ] Build succeeds: `make build`
- [ ] Manual check: تمرير المخرجات إلى `jq .` للتأكد من صحة JSON، وفحص الأعمدة في CSV.

**Dependencies:** Task 8

**Files likely touched:**
- `cmd/netlog/cmd_app.go`
- `cmd/netlog/cmd_app_test.go`
- `cmd/netlog/main.go`

**Estimated scope:** Medium (3 files)

---

## Checkpoint 4: After Tasks 7-9 (CLI Complete)
- [ ] جميع أوامر CLI (`today`, `report`, `app`, `version`) تعمل مع `--json`, `--csv`, `--bytes`.
- [ ] `make build` ينتج ثنائيين مستقلين (`bin/netlogd` و `bin/netlog`) بـ `CGO_ENABLED=0`.

---

## Task 10: تحصين systemd والصلاحيات الدنيا (Least Privilege)

**Description:** إنشاء ملفات التغليف والتشغيل (`packaging/netlogd.service`, `packaging/netlog.sysusers`, `packaging/netlog.tmpfiles`) بحيث تعمل `netlogd` بقدرات `CAP_BPF CAP_PERFMON CAP_DAC_READ_SEARCH` مع `ProtectSystem=strict` و `NoNewPrivileges=true`، والتحقق من قراءة `netlog` بدون `sudo` عبر مجموعة `netlog`.

**Acceptance criteria:**
- [ ] `systemd-analyze verify packaging/netlogd.service` يمر دون أخطاء حرجة (عند توفره).
- [ ] الخدمة لا تعمل بصلاحية `root` كاملة بل بالقدرات المحددة ومقيدة الكتابة في `/var/lib/netlog` فقط.
- [ ] مستخدم عادي ضمن مجموعة `netlog` يمكنه تشغيل `netlog today` بدون `sudo`.

**Verification:**
- [ ] Tests pass: `make test`
- [ ] Build succeeds: `make build`
- [ ] Manual check: التحقق عبر `systemd-analyze security` أو فحص حقول الخدمة والصلاحيات على النظام.

**Dependencies:** Task 6, Task 9

**Files likely touched:**
- `packaging/netlogd.service`
- `packaging/netlog.sysusers`
- `packaging/netlog.tmpfiles`
- `Makefile`

**Estimated scope:** Medium (4 files)

---

## Task 11: اختبارات الدقة والأداء والموارد (Benchmarks & KPIs)

**Description:** تنفيذ حزمة اختبارات التحقق من مقاييس النجاح (KPIs): مقارنة الدقة مع `/sys/class/net/<iface>/statistics/` تحت تحميل فعلي (≤ 5% فرق)، وقياس استهلاك الذاكرة (< 20MB RSS) والمعالج (< 2%) لـ `netlogd`، وزمن استجابة CLI (< 200ms) على قاعدة بيانات سنة كاملة.

**Acceptance criteria:**
- [ ] زمن تنفيذ `netlog report --days 365` أقل من `200ms` على قاعدة بيانات تحتوي 50 تطبيقاً × 8760 ساعة.
- [ ] ذاكرة `netlogd` المقاسة (RSS) أقل من `20 MB` واستهلاك CPU ≤ `2%` أثناء التحميل.
- [ ] هامش الخطأ بين إجمالي `netlog` وعداد كرت الشبكة ≤ `5%` في اختبار التحميل القياسي.

**Verification:**
- [ ] Tests pass: `go test -bench=. ./internal/report/... ./internal/storage/...`
- [ ] Build succeeds: `make build`
- [ ] Manual check: توثيق أرقام القياس الفعلية (RSS, CPU%, Query Latency, Accuracy %) وتحديث حالة المشروع.

**Dependencies:** Task 10

**Files likely touched:**
- `internal/report/benchmark_test.go`
- `internal/collector/accuracy_integration_test.go`

**Estimated scope:** Small (2 files)

---

## Final Checkpoint: Project v1.0 Sign-off
- [ ] جميع الاختبارات (`go test ./...` و `go vet ./...`) تمر بنجاح.
- [ ] جميع متطلبات `PRD.md` و `REQUIREMENTS.md` محققة وموثقة بالأرقام الفعلية.
- [ ] مراجعة نهائية للكود والوثائق مع المستخدم.
