# مرجع أوامر `netlog`

**العربية** | [English](../en/CLI_REFERENCE.md)

تشغيل `netlog` بدون أي أمر فرعي يعادل تشغيل `netlog today`.

---

## مجموعات الأوامر

| المجموعة | الأمر | الوصف |
|---|---|---|
| **MONITORING** | `top` (اختصار: `live`) | مراقبة الاستهلاك اللحظي كل ثانية بواجهة طرفية تفاعلية |
| **REPORTS** | `today` | ملخص سريع لاستهلاك اليوم (يدعم `--by hour`) |
| **REPORTS** | `report` | تقرير مفصل حسب فترة زمنية أو تجميع زمني |
| **REPORTS** | `app <name>` | السجل الزمني لاستهلاك تطبيق محدد |
| **REPORTS** | `sessions [offset]` | عرض جلسات تشغيل الجهاز أو فحص جلسة محددة (`0`, `-1`...) |
| **SYSTEM** | `status` | حالة `netlogd` ووقت التشغيل ودعم BTF وحجم القاعدة والـ Drops |
| **SYSTEM** | `doctor` | تشخيص البيئة (BTF، الـ Socket، مجموعة `netlog`، قاعدة البيانات) |
| **UTILITIES** | `completion` | توليد الإكمال التلقائي للطرفية (`bash`، `zsh`، `fish`) |
| **UTILITIES** | `version` | عرض رقم الإصدار |

---

## الأعلام العامة (Global Flags)

| العلم | الاختصار | الافتراضي | الوظيفة |
|---|---|---|---|
| `--format <fmt>` | `-f` | `table` | تنسيق المخرجات: `table`، `json`، `csv` (`NETLOG_FORMAT`) |
| `--bytes` | `-b` | `false` | عرض الأرقام بالبايت الخام |
| `--config <path>` | `-C` | `/etc/netlog/config.toml` | مسار ملف الإعدادات (`NETLOG_CONFIG`) |
| `--db <path>` | — | من الإعدادات | تحديد مسار قاعدة SQLite مباشرة |
| `--no-color` | — | `false` | تعطيل الألوان (يحترم أيضاً `NO_COLOR`) |
| `--no-header` | — | `false` | إخفاء سطر العناوين في `table` و`csv` |

---

## أعلام التصفية المشتركة (`top`, `today`, `report`, `app`, `sessions`)

| العلم | الاختصار | الافتراضي | الوظيفة |
|---|---|---|---|
| `--iface <name>` | `-i` | `""` (الكل) | تصفية حسب الواجهة (`wlan0`, `eth0`, `wg0`) |
| `--scope <scope>` | `-s` | `all` | نطاق الشبكة: `all`، `wan`، `lan` |
| `--proto <proto>` | `-p` | `all` | البروتوكول: `all`، `tcp`، `udp` |
| `--limit <n>` | `-n` | `0` (`20` في `sessions`) | تحديد عدد الأسطر المعروضة |
| `--sort <field>` | `-S` | `total` | الفرز حسب: `total`، `rx`، `tx`، `name` |

---

## الاستعلام الزمني وجلسات التشغيل (`report`, `app`, `today`, `sessions`)

### `--last <duration>` (`report`, `app`)
مدة نسبية رجوعاً من الآن. الحد الأدنى للدقة `1h` (أي مدة أقل مثل `30m` تُرفض برمز خروج `2` وتوجّهك إلى `netlog top`).
- الوحدات المدعومة: `h` (ساعات مثل `24h`)، `d` (أيام مثل `7d`)، `w` (أسابيع مثل `2w`)، `mo` (أشهر تقويمية مثل `1mo`، `3mo`)، `y` (سنوات تقويمية مثل `1y`).

### `--period <name>` (`report`, `app`)
فترات مسماة جاهزة:
- `today`, `yesterday`, `week` (`this-week`), `last-week`, `month` (`this-month`), `last-month`, `year` (`this-year`), `all`, `boot`.

### `--from` / `--to` (`report`, `app`)
- الصيغ المدعومة: `YYYY-MM-DD`, `YYYY-MM-DD HH:MM`, `YYYY-MM-DDTHH:MM`, `RFC3339`, `today`, `yesterday`.
- يمكن تمرير `--from` بمفرده ليُضبط `--to` تلقائياً إلى الوقت الحالي.

### `--boot [offset]` / `-B` (`report`, `app`)
التصفية حسب جلسة إقلاع الجهاز (`0` = الحالية، `-1` = السابقة...). لا يجوز جمعه مع `--days` أو `--month` أو `--last` أو `--period` أو `--from`/`--to`.

### `--by <unit>` (`today`, `report`, `app`, `sessions <offset>`)
- `today`: `hour`
- `report`, `app`, `sessions <offset>`: `hour`, `day`, `week` (`YYYY-Www`), `month` (`YYYY-MM`)

---

## اختصارات لوحة المفاتيح في `netlog top`

| المفتاح | الوظيفة |
|---|---|
| `s` | تبديل الفرز (`total` ← `rx` ← `tx` ← `name`) |
| `p` | تبديل البروتوكول (`all` ← `tcp` ← `udp`) |
| `w` | تبديل النطاق (`all` ← `wan` ← `lan`) |
| `Space` | إيقاف مؤقت / استئناف التحديث |
| `r` | تصفير عدادات الجلسة والذروة |
| `q` / `Esc` / `Ctrl+C` | الخروج النظيف |

---

## رموز الخروج (Exit Codes)

| الرمز | المعنى |
|---|---|
| `0` | نجاح |
| `1` | خطأ تشغيل أو قاعدة بيانات أو فشل فحص `doctor` |
| `2` | خطأ في صيغة الأوامر أو الأعلام أو الإعدادات |
| `3` | خدمة `netlogd` غير متاحة (`top` / `status`) |
