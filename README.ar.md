# `netlog`

[English](README.md) | **العربية**

[![CI](https://github.com/0s-a/netlog/actions/workflows/ci.yml/badge.svg)](https://github.com/0s-a/netlog/actions/workflows/ci.yml)

أداة **`netlog`** هي مراقب خفيف وعالي الدقة لاستهلاك الشبكة لكل تطبيق على لينكس، تعتمد على مجسّات **eBPF** (`fentry`/`fexit` CO-RE)، وخدمة Go خفيفة (**`netlogd`** ببصمة ذاكرة `~8–10 MiB`)، وتخزين **SQLite WAL**، وواجهة أوامر وطرفية تفاعلية (**`netlog`**).

---

## المميزات الرئيسية

- **دقة على مستوى النواة:** قياس حركة `TCP` و`UDP` (تحميل ورفع) لكل تطبيق مباشرة في نواة لينكس (بدقة `0.25%` مقارنة بـ sysfs).
- **خفة فائقة:** تفريغ بدون فقدان عبر `BatchLookupAndDelete` مع `GOGC=50` و`GOMEMLIMIT=32MiB`، وبث لحظي كسول يعمل فقط أثناء فتح `netlog top`.
- **لوحة مراقبة تفاعلية (`netlog top`):** واجهة ANSI/Unicode بدون وميض تعرض الرسوم اللحظية والسرعات واختصارات لوحة المفاتيح (`s` فرز، `p` بروتوكول، `w` نطاق، `Space` إيقاف مؤقت، `r` تصفير، `q` خروج).
- **تتبع جلسات الإقلاع (`netlog sessions` / `--boot`):** فصل بيانات كل تشغيل للجهاز عبر `boot_id` لاستعراض الجلسة الحالية أو الجلسات السابقة (`netlog sessions -1`، `netlog report --boot`).
- **استعلام زمني مرن:** دعم `--last` (`24h`, `7d`, `2w`, `1mo`, `1y`)، و`--period` (`today`, `yesterday`, `week`, `last-week`, `month`, `last-month`, `year`, `all`, `boot`)، و`--from` بمفرده، و`--by hour|day|week|month`.
- **تفصيل LAN/WAN والواجهة والبروتوكول:** تسجيل الشبكة المحلية والإنترنت بشكل منفصل افتراضياً (`track_lan = true`) مع تصفية `--scope` و`-i` و`-p`.
- **تجميع التطبيقات والألوان:** توحيد العمليات الفرعية للمتصفحات وتطبيقات Electron، وتلوين الجداول والتقارير مع احترام `--no-color` و`NO_COLOR` وPipes.

---

## التثبيت السريع

### البناء والتثبيت (لينكس، نواة 5.8+ مع BTF)

```bash
git clone https://github.com/0s-a/netlog.git
cd netlog
make generate && make build
sudo make install
```

أضف مستخدمك إلى مجموعة `netlog` لاستخدام الأداة بدون `sudo`:

```bash
sudo usermod -aG netlog $USER
newgrp netlog
```

---

## أمثلة الاستخدام

```bash
# المراقبة اللحظية التفاعلية
netlog top

# استهلاك اليوم (ملخص أو بالساعة مع رسم بياني)
netlog today -c
netlog today --by hour -c

# جلسات تشغيل الجهاز
netlog sessions
netlog sessions -1
netlog report --boot -c

# التقارير والوحدات الزمنية
netlog report --last 2w --by day -c
netlog report --period month --by week -i wlan0 -s wan
netlog report --from yesterday -p tcp

# سجل تطبيق محدد
netlog app firefox --by week --last 1mo -c

# التشخيص وحالة الخدمة
netlog status
netlog doctor
netlog today -f json
```

---

## الإعدادات

ملف الإعدادات الافتراضي في `/etc/netlog/config.toml` (انظر [`packaging/config.toml.example`](packaging/config.toml.example)):

```toml
[storage]
db_path = "/var/lib/netlog/netlog.db"
flush_interval_sec = 60
retention_days = 180

[network]
interface = "all"
ignore_loopback = true
ignore_lan_ipv4 = true
ignore_lan_ipv6 = true
track_lan = true

[filtering]
excluded_apps = []
group_apps = true
```

---

## التوثيق

- [دليل الاستخدام المفصّل (PDF)](docs/ar/netlog-user-guide.pdf)
- [المعمارية التقنية](docs/ar/ARCHITECTURE.md)
- [مرجع الأوامر](docs/ar/CLI_REFERENCE.md)
- [سجل التغييرات](CHANGELOG.ar.md)
- [دليل المساهمة](CONTRIBUTING.md)
- [الأمان](SECURITY.md)
