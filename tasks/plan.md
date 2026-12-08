# خطة التنفيذ المعمارية: مشروع `netlog` (v1.0)

## نظرة عامة (Overview)
تهدف الخطة إلى بناء نظام مراقبة استهلاك الشبكة لكل تطبيق على لينكس عبر مكونين معزولين: خدمة خلفية `netlogd` (تعتمد على eBPF CO-RE و Go و SQLite WAL)، وأداة سطر أوامر `netlog` لاستعراض التقارير التاريخية وتصديرها بصيغ `Table / JSON / CSV`. تركز الخطة على إثبات الفرضيات عالية المخاطرة أولاً (نقاط ربط eBPF، استخلاص `ifindex`، وصلاحيات SQLite WAL) ثم بناء شرائح عمودية قابلة للاختبار التدريجي.

---

## مخطط الاعتماديات (Dependency Graph)

```text
[Task 0: Toolchain & Repo Setup]
        │
        ├──► [Task 1: Config & IP Filter] ──────────────────────────┐
        │                                                           │
        ├──► [Task 2: eBPF Spike & Hook Verification]               │
        │           │                                               │
        │           ▼                                               ▼
        │    [Task 4: Collector & Proc/Comm Resolver] ──► [Task 6: netlogd Pipeline & Batching]
        │                                                           ▲
        └──► [Task 3: Storage Schema, WAL & Migrations] ────────────┤
                    │                                               │
                    ├──► [Task 5: Retention & Concurrency]          │
                    │                                               │
                    └──► [Task 7: Report Query Engine] ─────────────┘
                                │
                                ├──► [Task 8: CLI `today` & `report` + Formatting]
                                ├──► [Task 9: CLI `app <name>` & `--json`/`--csv`]
                                │
                                ▼
                         [Task 10: Systemd Hardening & Least Privilege]
                                │
                                ▼
                         [Task 11: Accuracy, Load & Performance Benchmarks]
```

---

## القرارات المعمارية الرئيسية (Architecture Decisions)

1. **خطافات eBPF عبر `fentry`/`fexit` على طبقة الـ Socket + `PERCPU_HASH`:**
   * التبرير: توفر سياق العملية (`tgid`, `group_leader->comm`) دون الحاجة لـ `CAP_NET_ADMIN` (تعمل بـ `CAP_BPF` + `CAP_PERFMON` فقط)، وتتجنب تنافس الأقفال بين أنوية المعالج عبر خرائط `PERCPU_HASH`.
2. **معرف التطبيق بالجمع بين `tgid` و `/proc/<tgid>/exe` و `comm` النواة:**
   * التبرير: يمنع تشتت التقارير بأسماء الخيوط (Threads)، يتجاوز حد الـ 15 حرفاً في `comm` للعمليات الحية، ويحفظ العمليات قصيرة العمر (`curl`) عبر النسخة الملتقطة في النواة.
3. **قاعدة بيانات SQLite بوضع `WAL` + `WITHOUT ROWID` + `modernc.org/sqlite`:**
   * التبرير: خالية من CGO (ملف تنفيذي واحد)، تضمن التزامن بين القراءة والكتابة، وتسرّع استعلامات النطاقات الزمنية السنوية لتبقى دون 200ms.
4. **تخزين الطابع الزمني بالساعة في UTC (`hour_ts`) والتحويل محلياً عند العرض:**
   * التبرير: يمنع مشاكل التوقيت الصيفي (DST) ويفصل التخزين المرجعي عن تفضيلات العرض الزمنية للمستخدم.
5. **اختبار معضلة SQLite WAL + القراءة بدون Sudo مبكراً (Task 3 / Task 10):**
   * التبرير: لأن SQLite WAL يحتاج عادةً صلاحية وصول إلى `-shm`، سيتم التحقق مبكراً من أفضل نمط صلاحيات (`0660 root:netlog` + `PRAGMA query_only=ON` مقابل Read-only Unix Socket) قبل تغليف الخدمة في systemd.

---

## قائمة المهام المرحلية (Task List)

### المرحلة 0: التجهيز وإثبات المخاطر (Phase 0: Foundation & High-Risk Spike)
- [x] **Task 0:** تجهيز بيئة البناء (Go, Clang, LLVM, bpftool) وبنية المستودع و `Makefile` و `vmlinux.h`.
- [x] **Task 1:** بناء حزمة `internal/config` (قراءة TOML والتحقق) وحزمة `internal/filter` (تصفية Loopback و RFC1918 و IPv6).
- [x] **Task 2 (Spike):** نموذج أولي لبرنامج eBPF CO-RE (`fentry`/`fexit` لـ TCP/UDP) للتحقق من Verifier وقياس دقة العدادات واستخراج `ifindex`.

#### نقطة تحقق (Checkpoint 1: eBPF & Config Ready)
- [x] برنامج eBPF يترجم ويُحمّل بنجاح على النواة `6.12.107+deb13-amd64` دون أخطاء Verifier.
- [x] اختبارات الوحدة للإعدادات وتصفية الشبكات المحلية تمر بالكامل.

---

### المرحلة 1: التخزين ومحرك جمع البيانات (Phase 1: Storage & Collector)
- [x] **Task 3:** بناء حزمة `internal/storage` (اتصال SQLite CGO-free، تفعيل `WAL`، جدول `traffic_hourly`، ونظام Migrations التلقائي).
- [x] **Task 4:** بناء حزمة `internal/collector` لقراءة خرائط `PERCPU_HASH` ذرياً وحل أسماء التطبيقات (`/proc/<tgid>/exe` مع fallback إلى `comm` و LRU Cache).
- [x] **Task 5:** تنفيذ سياسة الاحتفاظ بالبيانات (`Retention`) واختبارات التزامن (قراءة متزامنة مع الكتابة).

#### نقطة تحقق (Checkpoint 2: Data Layer Verified)
- [x] جميع اختبارات `storage` و `collector` (بما فيها `-race`) تمر بنجاح.
- [x] التحقق من وجود ملف قاعدة بيانات صالح مع `WAL` وتحديث تزايدي سليم (`UPSERT`).

---

### المرحلة 2: الخدمة الخلفية `netlogd` (Phase 2: Daemon Pipeline)
- [x] **Task 6:** بناء `cmd/netlogd` (ربط `config` + `collector` + `storage`، حلقة التفريغ الدورية، تنظيف البيانات القديمة، والإغلاق الآمن على `SIGTERM`/`SIGINT`).

#### نقطة تحقق (Checkpoint 3: Daemon End-to-End)
- [x] تشغيل `netlogd` محلياً يسجل حركة تطبيق فعلي (مثل `curl`) ويفرغها للقاعدة عند الإيقاف أو انتهاء المؤقت.

---

### المرحلة 3: محرك التقارير وأداة `netlog` CLI (Phase 3: Reporting & CLI)
- [x] **Task 7:** بناء حزمة `internal/report` (استعلامات `Today` و `Range` و `AppTimeline`، تحويل المناطق الزمنية، وتنسيق الوحدات B/KB/MB/GB و `--bytes`).
- [x] **Task 8:** بناء واجهة CLI لأمرَي `netlog today` و `netlog report` مع دعم جدول الطرفية والفلاتر (`--days`, `--month`, `--from`, `--to`).
- [x] **Task 9:** بناء أمر `netlog app <name>` ودعم التصدير `--json` و `--csv` في كافة الأوامر.

#### نقطة تحقق (Checkpoint 4: CLI Complete)
- [x] جميع الأوامر المحددة في FR-08 حتى FR-12 تعمل وتُصدر مخرجات متسقة في صيغ Table / JSON / CSV.

---

### المرحلة 4: التحصين الأمني والاختبارات القياسية (Phase 4: Hardening & Benchmarks)
- [x] **Task 10:** إعداد ملف `netlogd.service` (Capabilities مقيدة + `ProtectSystem=strict` + مجموعة `netlog`) والتحقق من القراءة بدون `sudo`.
- [x] **Task 11:** اختبارات التكامل والضغط (مقارنة الدقة ≤ 5% مع `/sys/class/net/`، استهلاك RAM < 20MB و CPU < 2%، وزمن استعلام < 200ms لبيانات سنة كاملة).

#### نقطة تحقق نهائية (Final Checkpoint: v1.0 Ready)
- [x] استيفاء جميع بنود Acceptance Criteria ومقاييس النجاح (KPIs) في `PRD.md` و `REQUIREMENTS.md`.

---

## المخاطر واستراتيجيات التخفيف (Risks & Mitigations)

| الخطر (Risk) | الأثر (Impact) | استراتيجية التخفيف (Mitigation) |
|---|---|---|
| عدم توفر `ifindex` موثوق في `tcp_sendmsg` / `udp_sendmsg` أو تعذر قراءة `sk_dst_cache` | **عالٍ** (يؤثر على FR-13) | إثبات الفرضية في **Task 2 (Spike)** مبكراً؛ والبديل ربط `sock` في `ip_output`/`ip_rcv` أو `cgroup_skb` إذا لزم الأمر. |
| فشل `netlog` CLI بقراءة SQLite WAL بصلاحيات `0640` بسبب قفل `-shm` | **عالٍ** (يؤثر على NFR-05/07) | اختبار السلوك عملياً في **Task 3/10**، والاختيار بين صلاحيات `0660 root:netlog` + `query_only=ON` أو Socket للقراءة فقط. |
| تجاوز `modernc.org/sqlite` + `cilium/ebpf` لسقف الذاكرة 20MB RAM | **متوسط** (يؤثر على NFR-01) | قياس RSS في **Task 11**، تقليل حجم SQLite `cache_size`، وتحديد سقف لحجم LRU Cache وعدد عناصر خرائط eBPF. |
| ضياع دقة البايتات بسبب الترويسات (Headers) في الحزم الصغيرة (هامش 5%) | **متوسط** (يؤثر على NFR-08) | التثبت في **Task 11** عبر تحميل ملف 1Gbps ومقارنة النتيجة مع `/sys/class/net/`؛ وتطبيق تقدير ترويسة إذا دعت الحاجة. |
| تشوّه أسماء التطبيقات المتعددة الخيوط أو المفسرات (`python3`, `firefox`) | **منخفض/متوسط** | استخدام `tgid` و `group_leader->comm` داخل النواة مع حل `/proc/<tgid>/exe` في مساحة المستخدم. |

---

## أسئلة مفتوحة للمراجعة والقرار (Open Questions)

قبل الانتقال لبدء التنفيذ، يرجى تأكيد القرارات التالية:
1. **تثبيت أدوات البناء:** هل نوافق على تثبيت حزم `golang`, `clang`, `llvm`, `bpftool` (أو استخدام Docker builder) على هذا الجهاز لتشغيل خطوات البناء واختبارات eBPF؟
2. **معيار القراءة بدون `sudo` في SQLite WAL (NFR-05 vs NFR-07):** هل تفضل:
   * **(أ) البساطة المباشرة:** منح مجموعة `netlog` صلاحية `0660` على القاعدة و`-shm`/`-wal` مع فتح CLI في وضع `PRAGMA query_only = ON`؟
   * **(ب) العزل الصارم:** إبقاء قاعدة البيانات لـ `netlogd` فقط (`0600`) وتوفير Read-only Unix Socket (`/run/netlog/query.sock`) لأمر `netlog` (مع fallback للقراءة المباشرة لو احتيج)؟
3. **سياسة الاحتفاظ الافتراضية:** اعتماد **180 يوماً (6 أشهر)** كافتراضي (موافقاً لـ `PRD.md`) مع قابلية التعديل في `config.toml`، أم **365 يوماً**؟
4. **معيار عرض الوحدات:** هل نعتمد `1024` (KiB/MiB/GiB أو KB/MB/GB بمضاعفات 1024) أم `1000` (SI القياسي للشبكات)؟
