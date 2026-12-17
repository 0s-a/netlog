# netlog

[![CI](https://github.com/0s-a/netlog/actions/workflows/ci.yml/badge.svg)](https://github.com/0s-a/netlog/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/0s-a/netlog)](https://github.com/0s-a/netlog/releases/latest)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Linux eBPF CO-RE](https://img.shields.io/badge/Linux-5.8%2B%20eBPF%20CO--RE-orange)](https://ebpf.io/)

**أداة خفيفة لمراقبة وحساب استهلاك الشبكة لكل تطبيق على لينكس (`amd64` و`arm64`) باستخدام `eBPF`.**

تتتبع `netlog` استهلاك الإنترنت التاريخي واللحظي لبروتوكولَي TCP وUDP **لكل تطبيق على حدة** بأقل عبء ممكن، وتتكون من مكونين منفصلين:
- **`netlogd`**: خدمة خلفية تستخدم **eBPF CO-RE** (`fentry`/`fexit` على خطافات المقابس في النواة) و**SQLite (`WAL`)** لتجميع الاستهلاك في الذاكرة وتفريغه دورياً إلى القرص.
- **`netlog`**: أداة سطر أوامر سريعة لاستعراض تقارير اليوم والتقارير التاريخية واللحظية بصيغ `Table` و`JSON` و`CSV`.

> **اللغة / Language:** **العربية** | [English](README.md)
>
> **الوثائق (`docs/`):**
> - العربية: [وثيقة المنتج (PRD)](docs/ar/PRD.md) · [المتطلبات](docs/ar/REQUIREMENTS.md) · [المواصفة الفنية](docs/ar/SPEC.md) · [خارطة الطريق](docs/ar/ROADMAP.md) · [سجل التغييرات](CHANGELOG.ar.md)
> - English: [PRD](docs/en/PRD.md) · [Requirements](docs/en/REQUIREMENTS.md) · [Spec](docs/en/SPEC.md) · [Roadmap](docs/en/ROADMAP.md) · [Changelog](CHANGELOG.md)

```text
$ netlog today
APP              RX        TX       TOTAL
firefox-esr      42.18 MB  3.12 MB  45.30 MB
dockerd          12.40 MB  1.05 MB  13.45 MB
curl              6.11 KB  1.99 KB   8.10 KB
TOTAL            54.59 MB  4.17 MB  58.76 MB
```

---

## لماذا `netlog`؟

| الميزة | `netlog` | `vnstat` | `nethogs` |
|---|---|---|---|
| **تفصيل لكل تطبيق** | نعم | لا (على مستوى الواجهة فقط) | نعم |
| **تخزين تاريخي (أيام/أشهر)** | نعم (SQLite WAL) | نعم | لا (يُفقد عند الإغلاق) |
| **التقاط الأوامر القصيرة (`curl`)** | نعم (`comm` من النواة) | غير متاح | غالباً تفوته |
| **استثناء LAN / Loopback** | نعم (IPv4 وIPv6) | لا | جزئي |
| **تصدير JSON / CSV** | نعم | نعم | لا |
| **استعلام بدون `sudo`** | نعم (مجموعة `netlog`) | نعم | لا (يتطلب `sudo`) |

---

## الميزات

- **محاسبة لكل تطبيق:** التقاط `tgid` و`comm` مباشرة من النواة (لرصد العمليات قصيرة العمر مثل `curl`) وحل الاسم التنفيذي الكامل عبر `/proc/<tgid>/exe`.
- **تصفية محلية ذكية:** استثناء Loopback (`127.0.0.0/8`، `::1`)، والشبكات المحلية IPv4 (`RFC 1918`، `169.254.0.0/16`) وIPv6 (`fc00::/7`، `fe80::/10`) لحساب استهلاك الإنترنت الفعلي فقط (مع خيار `track_lan` لفصلها بدل حذفها).
- **حماية الأقراص (SSD-Friendly):** التجميع داخل `BPF_MAP_TYPE_PERCPU_HASH` والتفريغ إلى SQLite بفترة قابلة للضبط (الافتراضي: 60 ثانية) مع تفريغ آمن عند `SIGINT`/`SIGTERM`.
- **استعلامات تاريخية فائقة السرعة:** جداول مجمّعة مسبقاً (`traffic_hourly` و`traffic_daily` بنمط `WITHOUT ROWID`) تعيد ملخص سنة كاملة في **~25ms**.
- **ملفات تنفيذية مستقلة بدون CGO:** مبنية بلغة Go مع `cilium/ebpf` و`modernc.org/sqlite`.
- **أمان بأقل صلاحية:** تعمل `netlogd` تحت مستخدم مخصص `netlog` بصلاحيات `CAP_BPF` و`CAP_PERFMON` و`CAP_DAC_READ_SEARCH` وعزل `ProtectSystem=strict` و`NoNewPrivileges=true`، ويستطيع أعضاء مجموعة `netlog` القراءة بدون `sudo`.

---

## المتطلبات

- **وقت التشغيل:** نواة لينكس **5.8+** مع تفعيل BTF (`/sys/kernel/btf/vmlinux`).
- **البناء:** Go 1.24+، `clang`، `llvm` (`llvm-strip`)، `bpftool`، `libbpf-dev`.

---

## التثبيت السريع (إصدار جاهز)

```bash
curl -fsSL https://raw.githubusercontent.com/0s-a/netlog/main/packaging/install.sh | sudo bash
```

لإلغاء التثبيت (`--purge` يحذف أيضاً `/etc/netlog` و`/var/lib/netlog`):

```bash
curl -fsSL https://raw.githubusercontent.com/0s-a/netlog/main/packaging/install.sh | sudo bash -s -- --uninstall
```

---

## البناء والتثبيت من المصدر

```bash
# إعادة توليد vmlinux.h (اختياري) وربط eBPF بلغة Go
make generate

# بناء الملفات التنفيذية المستقلة: bin/netlogd و bin/netlog
make build

# تثبيت الملفات التنفيذية وخدمة systemd ومجموعة netlog
make install

# تشغيل اختبارات الوحدة والفحص الساكن
make test
make vet

# تشغيل اختبارات التكامل على النواة الحية (يتطلب sudo)
make test-integration
```

سجّل الخروج وأعد الدخول (أو نفّذ `newgrp netlog`) للاستعلام دون `sudo`.

---

## استخدام سطر الأوامر (`CLI`)

تشغيل `netlog` دون أمر فرعي يعرض ملخص اليوم (`netlog today`).

```bash
# استهلاك اليوم (كل الواجهات أو واجهة محددة)
netlog
netlog today -n 10 -c
netlog today -i wlan0 -s all    # النطاق: wan (افتراضي) أو lan أو all

# التقارير التاريخية (الافتراضي: آخر 7 أيام)
netlog report --last 24h
netlog report --days 30 -S rx   # الفرز: total (افتراضي) أو rx أو tx أو name
netlog report --month 2026-12
netlog report --from 2026-12-01 --to 2026-12-08 -i eth0

# السجل الزمني لتطبيق محدد
netlog app firefox-esr --by day -c
netlog app curl --last 7d --by hour -i wlan0

# المراقبة اللحظية (اسم بديل: live) وفحص الخدمة
netlog top -p udp -n 5
netlog top -i wlan0 --interval 2s --stream
netlog status -f json
netlog doctor

# الإكمال التلقائي (bash, zsh, fish) وصفحات الدليل man
netlog completion bash > /etc/bash_completion.d/netlog
make man                        # يولّد صفحات man في bin/man/

# التصدير والسكربتات (يحترم NETLOG_FORMAT و NETLOG_CONFIG و NO_COLOR)
netlog today -p tcp -s all
netlog report --days 30 -f csv --no-header > usage.csv
netlog today -f json -b
```

رموز الخروج: `0` نجاح، `1` خطأ عام/قاعدة بيانات، `2` خطأ في الصيغة أو الإعدادات، `3` تعذّر الاتصال بـ `netlogd`.

---

## الإعدادات (`/etc/netlog/config.toml`)

```toml
[storage]
db_path = "/var/lib/netlog/netlog.db"
flush_interval_sec = 60
retention_days = 180

[network]
interface = "all"          # "all" أو اسم واجهة مثل "enp2s0"
ignore_loopback = true
ignore_lan_ipv4 = true
ignore_lan_ipv6 = true
track_lan = false          # فعّله لتسجيل حركة LAN منفصلة (--scope lan|all)

[filtering]
excluded_apps = []
group_apps = true          # تجميع العمليات الفرعية (مثل Firefox/Chrome) تحت اسم واحد

# قواعد تجميع مخصصة اختيارية (اللاحقة '*' تطابق البادئة)
# [filtering.app_groups]
# "code*" = "vscode"
```

---

## هيكل المشروع

```text
netlog/
├── bpf/              # برنامج eBPF بلغة C (netlog.bpf.c) وvmlinux.h وbpf2go والاختبارات
├── cmd/
│   ├── netlog/       # نقطة دخول CLI والأوامر الفرعية وواجهة top التفاعلية
│   └── netlogd/      # نقطة دخول الخدمة الخلفية وحلقة التفريغ والاحتفاظ وIPC وsd_notify
├── docs/             # التوثيق ثنائي اللغة (en/ و ar/: PRD، المتطلبات، المواصفة، خارطة الطريق، tasks/)
├── internal/
│   ├── collector/    # محمّل eBPF، السحب الدفعي، وحل أسماء العمليات والواجهات
│   ├── config/       # قراءة والتحقق من إعدادات TOML
│   ├── ipc/          # خادم وعميل HTTP عبر Unix Domain Socket (/status, /live)
│   ├── report/       # حساب الفترات، استعلامات SQLite، ومنسّقات Table/JSON/CSV
│   └── storage/      # مخزن SQLite WAL بدون CGO، الترحيلات، التجميع اليومي، والاحتفاظ
└── packaging/        # وحدة systemd، sysusers، tmpfiles، nfpm.yaml، وسكربتات التثبيت والحزم
```

---

## الرخصة

رخصة MIT — راجع [LICENSE](LICENSE). كود النواة eBPF في `bpf/netlog.bpf.c` مرخّص بشكل مزدوج `MIT/GPL`.
