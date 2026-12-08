# المواصفة الفنية والمعمارية: أداة `netlog` (v1.0 - CLI Edition)

هذه الوثيقة هي المرجع الهندسي الموحد الناتج عن تحليل ومراجعة كل من [PRD.md](file:///mnt/date/my_project/netlog/PRD.md) و [REQUIREMENTS.md](file:///mnt/date/my_project/netlog/REQUIREMENTS.md)، وتُعد نقطة التحقق قبل بدء التنفيذ البرمجي.

---

## 1. مراجعة ومواءمة المتطلبات (Requirements Review & Reconciliation)

### 1.1 فحص البيئة الحالية (Observed Environment)
* **نظام التشغيل والنواة:** نواة لينكس `6.12.107+deb13-amd64` (متوافقة مع متطلب ≥ 5.8).
* **دعم BTF / CO-RE:** الملف `/sys/kernel/btf/vmlinux` متاح ومُفعّل.
* **واجهات الشبكة الحالية:** `lo`, `enp2s0`, `wlp3s0`, `docker0`, عدة جسور `br-*` وواجهات `veth*` و `pan1` — مما يؤكد أهمية تصفية الواجهات والحاويات في التصميم.
* **أدوات البناء المتوفرة حالياً:** `git`, `gcc`, `make`, `sqlite3`.
* **أدوات بناء مفقودة (متطلب أساسي قبل التطوير):** `go`, `clang`, `llvm`, `bpftool` (لتوليد `vmlinux.h` وترجمة برامج eBPF وتوليد ملفات `bpf2go`).

### 1.2 الفروقات والتعارضات المكتشفة بين PRD و REQUIREMENTS
| البند | في `PRD.md` | في `REQUIREMENTS.md` | القرار المقترح للتنفيذ |
|---|---|---|---|
| **سياسة الاحتفاظ بالبيانات** | افتراضي 6 أشهر (180 يوماً) وحذف تلقائي (§4.2) | مثال 365 يوماً، وحذف تلقائي أو يدوي (FR-07) | جعل `retention_days = 180` افتراضياً في `config.toml` مع تنفيذ تنظيف دوري في `netlogd`، إضافة أمر اختياري `netlog prune --older-than <days>` أو `--dry-run` عند الحاجة. |
| **التقارير اللحظية vs التاريخية** | الإصدار الأول يركز على التاريخية والـ CLI (§7 يستثني TUI) | المقدمة تذكر "التقارير التاريخية واللحظية" (§1) بدون أمر `live`/`top` في FR-08..12 | الاعتماد على أوامر `today`, `report`, `app` في v1.0. لتحديث بيانات `today` بشكل شبه لحظي، يُناقش دعم إشارة `SIGUSR1` أو تقليل فترة التفريغ في الإعدادات. |
| **صلاحيات قراءة SQLite WAL بدون sudo** | قراءة بدون `sudo` (§4.3) | مجموعة `netlog` تملك القاعدة للقراءة فقط + `WAL` (NFR-05, NFR-07) | **تنبيه تقني حرج:** وضع `WAL` في SQLite يتطلب كتابة/تعديل ملف `-shm` حتى عند القراءة (`mode=ro`) ما لم يكن الملف مفتوحاً للكتابة أو يتم استخدام Socket. (انظر §3.3 للحلول المعمارية). |
| **تحديد واجهة الشبكة (`eth0` vs `all`)** | مراقبة الإنترنت وتجاهل LAN/Loopback (§4.1) | خيار `interface = "all"` أو واجهة محددة مثل `eth0` (FR-13) | ربط قرار تصميم eBPF بحيث يوفر `ifindex` عند التصفية بواجهة محددة (انظر §3.1). |
| **حساب الوحدات (1000 vs 1024)** | غير محدد | عرض B, KB, MB, GB مع خيار `--bytes` (FR-12) | توحيد المعيار على **SI (1000)** أو **IEC (1024)** بشكل صريح؛ يُوصى بـ **1024 (KiB/MiB/GiB أو KB/MB/GB بمضاعفات 1024)** كافتراضي مع توثيقه بوضوح أو إضافة `--si`. |

### 1.3 الافتراضات الواجب تأكيدها (Assumptions)
1. الهدف في v1.0 هو المعمارية `x86_64` (وإمكانية `arm64` لاحقاً عبر CO-RE).
2. `netlog` يراقب حركة `IPv4` و `IPv6` لبروتوكولي `TCP` و `UDP` فقط (لا يشمل ICMP/ARP/raw).
3. التجميع في قاعدة البيانات يتم على مستوى **الساعة بالتوقيت المحلي المحول من UTC Epoch** (`hour_ts` مخزّن كـ UTC Unix Timestamp مقرباً لبداية الساعة) لضمان سلامة الحسابات عبر تغيّر التوقيت الصيفي (DST).
4. عمليات Docker/Containers على نفس المضيف تظهر بأسماء عملياتها (`comm` / `exe`) عندما تمر عبر Host Network Namespace، أما إذا كانت في Network Namespace منفصل، يجب أن تلتقط نقاط الربط في النواة حركة السوكتات بغض النظر عن الـ namespace (مع خيار تصفية واجهة/جسر `docker0` عند الحاجة).

---

## 2. الهيكلية والتقنيات المقترحة (Tech Stack & Project Structure)

### 2.1 التقنيات (Tech Stack)
* **لغة البرمجة:** Go 1.23+ (ملفات تنفيذية مستقلة بدون CGO).
* **محرك eBPF:** `github.com/cilium/ebpf` + `bpf2go` (مع `clang`/`llvm` وقت البناء فقط).
* **مكتبة SQLite:** `modernc.org/sqlite` (Pure Go, CGO-free حسب NFR-11).
* **ملف الإعدادات:** `github.com/BurntSushi/toml` (خفيف وقياسي لـ TOML).
* **واجهة الأوامر (CLI):** `github.com/spf13/cobra` أو `stdlib flag` + subcommands بسيطة (يُفضل `cobra` أو راوتر خفيف للحفاظ على استهلاك الذاكرة وحجم الملف التنفيذي صغيراً).

### 2.2 هيكل المشروع (Project Structure)
```text
netlog/
├── PRD.md
├── REQUIREMENTS.md
├── SPEC.md
├── tasks/
│   ├── plan.md
│   └── todo.md
├── Makefile                  # أوامر البناء، توليد eBPF، والاختبارات
├── go.mod
├── go.sum
├── bpf/
│   ├── headers/
│   │   └── vmlinux.h         # مولّد عبر bpftool btf dump
│   ├── netlog.bpf.c          # كود C الخاص بـ eBPF CO-RE
│   └── gen.go                # توجيه //go:generate go run github.com/cilium/ebpf/cmd/bpf2go
├── cmd/
│   ├── netlogd/
│   │   └── main.go           # نقطة دخول الخدمة الخلفية
│   └── netlog/
│       └── main.go           # نقطة دخول أداة CLI
├── internal/
│   ├── config/               # قراءة والتحقق من /etc/netlog/config.toml
│   ├── collector/            # تحميل برامج eBPF، قراءة الخرائط، واستيفاء أسماء التطبيقات
│   ├── storage/              # طبقة SQLite، WAL، Migrations، Batch Upsert، Retention
│   ├── report/               # استعلامات التقارير، تجميع اليوم/النطاق، تنسيق Table/JSON/CSV
│   └── filter/               # مطابقة IPv4/IPv6 Loopback & RFC1918/ULA/Link-Local
└── packaging/
    ├── netlogd.service       # ملف systemd المحصّن
    ├── config.toml.example   # نموذج الإعدادات الافتراضي
    └── sysusers-tmpfiles/    # تعريف مجموعة netlog ومسار /var/lib/netlog
```

---

## 3. القرارات المعمارية الحرجة (Deep Technical Analysis)

### 3.1 اختيار نقاط الربط في eBPF (eBPF Hook Strategy)
يمثل هذا القرار أكبر مخاطرة تقنية يجب حسمها والتحقق منها مبكراً:

* **لماذا ليست `tc` أو `xdp` أو `cgroup_skb` وحدها؟**
  * `tc`/`xdp` تعمل في طبقة الحزم (SoftIRQ) ولا تمتلك سياق العملية (`current` PID/comm)، كما تتطلب `CAP_NET_ADMIN` (غير مذكورة في NFR-04).
  * `cgroup_skb` تتطلب صلاحية إلحاق بالـ cgroup (`CAP_NET_ADMIN` في أغلب النوى) ولا تعطي `comm` مباشرة دون خريطة ربط `sock_cookie -> pid/comm`.
* **النهج الموصى به: `fentry` / `fexit` (أو `kprobe` كاحتياط) على طبقة الـ Socket:**
  * **TCP TX:** `fentry/tcp_sendmsg` (أو `fexit/tcp_sendmsg` لقراءة عدد البايتات المرسلة فعلياً من قيمة الإرجاع `ret > 0`).
  * **TCP RX:** `fentry/tcp_cleanup_rbuf(struct sock *sk, int copied)` حيث `copied > 0` يمثل البايتات المقروءة من تطبيق المستخدم في سياقه!
  * **UDP TX:** `fexit/udp_sendmsg` و `fexit/udpv6_sendmsg` (قيمة الإرجاع تمثل البايتات المرسلة).
  * **UDP RX:** `fexit/udp_recvmsg` و `fexit/udpv6_recvmsg` (قيمة الإرجاع > 0 تمثل حمولة UDP المستلمة في سياق العملية المستلمة).
  * **ملاحظة الصلاحيات:** جميع خطافات `fentry`/`fexit`/`kprobe` تعمل بصلاحيات `CAP_BPF` + `CAP_PERFMON` فقط (متوافق 100% مع NFR-04).
* **ملاحظة الدقة والتصفية بالواجهة (NFR-08 & FR-13):**
  1. **هامش الـ 5% (Headers Overhead):** الخطافات على مستوى `tcp_sendmsg`/`tcp_cleanup_rbuf` تقيس **حمولة التطبيق (Payload)**، بينما عدادات `/sys/class/net/<iface>/statistics/` تقيس **حزم الإيثرنت الكاملة** (شاملة ترويسات IP/TCP/UDP وإعادة الإرسال TCP Retransmissions). في الحزم الكبيرة (MTU 1500) يكون الفارق ~3.5%-4.5% (ضمن هامش 5%)، أما في الحزم الصغيرة جداً فقد يزيد الفارق.
  2. **تحديد `ifindex` في `fentry/tcp_sendmsg`:** من `sk->__sk_common.skc_bound_dev_if` أو عبر `sk->sk_dst_cache->dev->ifindex`. يجب اختبار موثوقية قراءة `sk_dst_cache->dev->ifindex` للاتصالات العادية وUDP غير المتصل في نموذج أولي مبكر (Spike) للتأكد من عمل فلتر `interface = "eth0"` بدقة.

### 3.2 ربط التطبيقات وهوية العملية (Process & App Resolution)
* داخل النواة: استخدام `(u32)(bpf_get_current_pid_tgid() >> 32)` للحصول على **TGID** (معرّف العملية الرئيسي وليس معرّف الخيط Thread ID)، مع `bpf_get_current_uid_gid()` و `bpf_get_current_comm()`.
* لماذا `tgid`؟ لأن متصفحاً مثل Firefox يطلق عشرات الخيوط بأسماء مختلفة؛ استخدام `tgid` مع قراءة اسم `group_leader->comm` (عبر CO-RE: `task = bpf_get_current_task_btf(); task->group_leader->comm`) يجمع خيوط العملية الواحدة تحت اسم واحد متسق!
* في `netlogd` (User-space): عند ظهور `tgid` جديد أثناء قراءة خريطة eBPF، يُحاول قراءة `/proc/<tgid>/exe` (يتطلب `CAP_DAC_READ_SEARCH` للعمليات المحمية) للحصول على الاسم الكامل للتنفيذي (بما يتجاوز حد 15 حرفاً في `comm`) وتخزينه في LRU/TTL Cache في الذاكرة؛ وإذا كانت العملية قصيرة العمر وانتهت قبل القراءة، يُعتمد على `comm` الملتقط من النواة مباشرة (تحقيق FR-02).

### 3.3 حل معضلة SQLite WAL مع القراءة بدون Sudo (NFR-05 & NFR-07)
* **المشكلة:** في SQLite مع `journal_mode=WAL`، عندما يفتح عميل (`netlog` CLI) قاعدة البيانات بصلاحية القراءة فقط على الملف (`0640 root:netlog`) بدون قدرة على فتح ملف `-shm` للكتابة، يفشل SQLite عادةً بخطأ `readonly database` لأن مشاركة ذاكرة الـ WAL (`-shm`) تتطلب صلاحية كتابة (ما لم يتم استخدام `immutable=1` الذي يكسر التزامن مع الكاتب الحي `netlogd`!).
* **الخيارات المتاحة (يجب حسم أحدها قبل التنفيذ):**
  1. **الخيار أ (مُوصى به للأمان):** تشغيل `netlogd` بقاعدة بيانات خاصة به `0640 netlog:netlog`، وتوفير **Unix Domain Socket** للقراءة فقط (`/run/netlog/query.sock`) بصلاحيات `0660 root:netlog`، فتستعلم أداة `netlog` من الـ Socket أو تقرأ DB مباشرة إذا كانت الخدمة متوقفة. *(ملاحظة: يجب التحقق من توافقه مع NFR-05 الذي يذكر "إسناد ملكية قاعدة البيانات لمجموعة netlog" مقابل مبدأ فصل القراءة المباشرة).*
  2. **الخيار ب (أبسط ومباشر مع NFR-05):** جعل مجلد `/var/lib/netlog` بصلاحيات `0750 netlog:netlog` والملفات `0660 netlog:netlog` للمستخدمين المضافين لمجموعة `netlog` (المصرح لهم أصلاً حسب NFR-05)، مع فتح الاتصال من `netlog` CLI بوضع `PRAGMA query_only = ON;` وبالمقابل السماح لـ SQLite باستخدام `-shm` بشكل سليم، أو اختبار سلوك `modernc.org/sqlite` مع `0640` و `WAL` عملياً على هذا النظام في مرحلة مبكرة!

### 3.4 بنية الخرائط في eBPF والتجميع (Zero-Drop Batching)
* **خريطة النواة:** `BPF_MAP_TYPE_PERCPU_HASH` (أو `BPF_MAP_TYPE_HASH` بحجم مبدئي 8192 عنصر) بمفتاح:
  ```c
  struct traffic_key_t {
      u32 tgid;
      u32 ifindex;
      char comm[16];
  };
  struct traffic_val_t {
      u64 rx_bytes;
      u64 tx_bytes;
  };
  ```
* استخدام `PERCPU_HASH` يمنع التنافس على الأقفال (Lock Contention) بين أنوية المعالج أثناء التحميل العالي (1Gbps+) ويحقق استهلاك CPU < 1%.
* كل 60 ثانية (فترة `flush_interval_sec`)، يقرأ `netlogd` المفاتيح، يحذف العناصر المقروءة (باستخدام `BatchLookupAndDelete` أو `Lookup` + `Delete` ذرياً لكل مفتاح)، يجمعها حسب `app_name` (بعد تطبيق قائمة الاستثناء `excluded_apps`)، ثم يكتبها في معاملة SQLite واحدة (`BEGIN IMMEDIATE ... COMMIT`).

### 3.5 مخطط قاعدة البيانات (SQLite Schema & Migrations)
```sql
-- PRAGMA journal_mode = WAL;
-- PRAGMA synchronous = NORMAL;
-- PRAGMA busy_timeout = 5000;

CREATE TABLE IF NOT EXISTS schema_migrations (
    version     INTEGER PRIMARY KEY,
    applied_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS traffic_hourly (
    hour_ts   INTEGER NOT NULL, -- UTC Unix timestamp مقرباً لبداية الساعة (ts - ts%3600)
    app_name  TEXT    NOT NULL, -- اسم التطبيق المحلول
    rx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (rx_bytes >= 0),
    tx_bytes  INTEGER NOT NULL DEFAULT 0 CHECK (tx_bytes >= 0),
    PRIMARY KEY (hour_ts, app_name)
) WITHOUT ROWID;

CREATE INDEX IF NOT EXISTS idx_traffic_app_hour ON traffic_hourly (app_name, hour_ts);
```
* **لماذا `WITHOUT ROWID`؟** لأن المفتاح الأساسي `(hour_ts, app_name)` مركب وفريد، واستخدام `WITHOUT ROWID` يقلل حجم القاعدة إلى النصف تقريباً ويسرّع عمليات `UPSERT` واستعلامات النطاق الزمني لتنفيذ أي تقرير في أقل من ~10-50ms (أفضل بكثير من سقف 200ms في NFR-03).
* **مزامنة التراكم (`UPSERT`):**
  ```sql
  INSERT INTO traffic_hourly (hour_ts, app_name, rx_bytes, tx_bytes)
  VALUES (?, ?, ?, ?)
  ON CONFLICT (hour_ts, app_name) DO UPDATE SET
      rx_bytes = rx_bytes + excluded.rx_bytes,
      tx_bytes = tx_bytes + excluded.tx_bytes;
  ```

---

## 4. العقود والواجهات (Config & CLI Contracts)

### 4.1 ملف الإعدادات (`/etc/netlog/config.toml`)
```toml
[storage]
db_path = "/var/lib/netlog/netlog.db"
flush_interval_sec = 60
retention_days = 180

[network]
interface = "all"          # "all" أو اسم واجهة مثل "enp2s0" أو "wlp3s0"
ignore_loopback = true
ignore_lan_ipv4 = true     # 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16
ignore_lan_ipv6 = true     # fc00::/7 (ULA), fe80::/10 (Link-Local)

[filtering]
excluded_apps = []         # مثال: ["sshd", "avahi-daemon"]
```

### 4.2 واجهة الأوامر (`netlog` CLI)
* **الأوامر:**
  * `netlog today [--json | --csv] [--bytes] [--limit N] [--config PATH]`
  * `netlog report [--days N | --month YYYY-MM | --from YYYY-MM-DD --to YYYY-MM-DD] [--json | --csv] [--bytes] [--limit N]`
  * `netlog app <name> [--days N | --from ... --to ...] [--by hour|day] [--json | --csv] [--bytes]`
  * `netlog version`
* **صيغة JSON الموحدة:**
  ```json
  {
    "period": { "from": "2026-12-08T00:00:00+03:00", "to": "2026-12-08T23:59:59+03:00" },
    "unit": "bytes",
    "total": { "rx_bytes": 1048576, "tx_bytes": 262144, "total_bytes": 1310720 },
    "apps": [
      { "app": "firefox", "rx_bytes": 1048576, "tx_bytes": 262144, "total_bytes": 1310720 }
    ]
  }
  ```
* **صيغة CSV الموحدة:**
  * للأوامر العامة (`today`, `report`): `app,rx_bytes,tx_bytes,total_bytes`
  * لأمر `app <name>`: `timestamp,rx_bytes,tx_bytes,total_bytes`

---

## 5. الأوامر والحدود واستراتيجية الاختبار

### 5.1 أوامر البناء والاختبار (Commands)
```bash
# توليد eBPF bindings + بناء الملفات التنفيذية
make generate
make build            # ينتج bin/netlogd و bin/netlog (CGO_ENABLED=0)

# الاختبارات والتحقق
go test ./...
go test -race ./internal/...
sudo go test -tags=integration ./internal/collector/...   # اختبارات eBPF الفعلية على النواة
golangci-lint run                                       # عند توفره أو go vet ./...
```

### 5.2 استراتيجية الاختبار (Testing Strategy)
1. **اختبارات الوحدة (Unit Tests - بدون صلاحيات خاصة):**
   * منطق تصفية IPv4/IPv6 (Loopback, RFC1918, ULA, Link-Local, Public IPs).
   * حسابات تقريب الساعات والمناطق الزمنية (`today`, `--days`, `--month`, `--from/--to`).
   * تنسيق الوحدات والـ `--json` / `--csv` والتحقق من سلامة المدخلات.
   * طبقة `storage`: Migrations، `UPSERT`، التزامن تحت `WAL`، وسياسة `Retention`.
2. **اختبارات التكامل للـ eBPF (`-tags=integration`):**
   * تحميل برنامج eBPF على النواة الحالية والتحقق من اجتياز **eBPF Verifier**.
   * توليد حركة محلية (`127.0.0.1`) والتحقق من استبعادها عند تفعيل `ignore_loopback`.
   * تحميل حجم معروف عبر TCP/UDP ومقارنته مع العداد المسجل والعدادات الرسمية في `/sys/class/net/<iface>/statistics/` للتأكد من هامش الخطأ ≤ 5%.
3. **اختبار الأداء والموارد:**
   * قياس RSS Memory (< 20MB) واستهلاك CPU (< 2%) لـ `netlogd` أثناء نقل بيانات عالية السرعة، وقياس زمن استعلام `netlog report` (< 200ms) على قاعدة تحتوي سنة كاملة من البيانات المولدة اصطناعياً (مثلاً 50 تطبيق × 8760 ساعة ≈ 438 ألف صف).

### 5.3 الحدود (Boundaries)
* **افعل دائماً (Always):** شغّل `go vet ./...` و `go test ./...` بعد كل تعديل؛ أغلق جميع موارد SQLite و eBPF بـ `Close()` عند الإيقاف؛ تحقّق من صحة قيم التكوين وتواريخ الإدخال عند الحدود.
* **اسأل أولاً (Ask First):** قبل تثبيت حزم على النظام (`apt install`)؛ قبل تعديل مخطط قاعدة البيانات بعد تأسيسه؛ قبل اختيار الحل النهائي لمشكلة صلاحيات `SQLite WAL -shm`؛ قبل تثبيت ملفات systemd في `/etc/systemd/system/`.
* **لا تفعل أبداً (Never):** كتابة بيانات إلى القرص لكل حزمة شبكة؛ استخدام `CGO_ENABLED=1`؛ تجاوز أو تعطيل التحقق من المدخلات؛ تشغيل `netlog` CLI بصلاحية `root` كمتطلب أساسي.
