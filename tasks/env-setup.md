# خطة تجهيز بيئة التطوير والاختبار: مشروع `netlog`

> المرجع: [SPEC.md](file:///mnt/date/my_project/netlog/SPEC.md) | [plan.md](file:///mnt/date/my_project/netlog/tasks/plan.md) | [todo.md](file:///mnt/date/my_project/netlog/tasks/todo.md)

---

## 1. الحالة الراهنة للنظام (Observed System Baseline)

| المكوّن | الحالة المرصودة حالياً | الجاهزية |
|---|---|---|
| **التوزيعة والمعمارية** | `Debian GNU/Linux 13 (trixie)` (`13.6`) — `x86_64` | جاهز |
| **نواة لينكس** | `6.12.107+deb13-amd64` (متطلب المشروع ≥ 5.8) | جاهز |
| **دعم BTF / CO-RE** | `/sys/kernel/btf/vmlinux` موجود (`4,964,214` بايت) | جاهز |
| **cgroup2** | مُفعّل على `/sys/fs/cgroup` | جاهز |
| **أدوات متوفرة** | `git`, `gcc`, `make`, `sqlite3`, `docker`, `linux-libc-dev (6.12.107-1)` | جاهز |
| **أدوات مفقودة** | `golang-go`, `clang`, `llvm`, `bpftool`, `libbpf-dev` | **يحتاج تثبيت** |

---

## 2. مسار التجهيز الموصى به (الخيار أ: التثبيت المباشر عبر APT)

### المرحلة 1: تثبيت سلسلة أدوات Go و eBPF
الحزم المرشحة المتوفرة في مستودعات `trixie/main` و `trixie-security`:
* `golang-go` (المرشح: `2:1.24~2` — أو `2:1.27~1~bpo13+1` من `trixie-backports` عند الحاجة)
* `clang` (المرشح: `1:19.0-63`) — لترجمة كود `netlog.bpf.c` إلى كود بايت eBPF
* `llvm` (المرشح: `1:19.0-63`) — يوفر `llvm-strip` المطلوب لـ `bpf2go`
* `bpftool` (المرشح: `7.5.0+6.12.121-1`) — لتوليد `vmlinux.h` وفحص برامج وخرائط eBPF الحية
* `libbpf-dev` (المرشح: `1:1.5.0-3`) — يوفر ترويسات `<bpf/bpf_helpers.h>` و `<bpf/bpf_core_read.h>` و `<bpf/bpf_tracing.h>`

**الأمر المقترح للتنفيذ:**
```bash
sudo apt-get update && sudo apt-get install -y \
  golang-go \
  clang \
  llvm \
  bpftool \
  libbpf-dev
```

*(اختياري لأدوات الجودة الإضافية: يمكن تثبيت `golangci-lint` أو `go install honnef.co/go/tools/cmd/staticcheck@latest` لاحقاً).*

---

### المرحلة 2: إعداد متغيرات البيئة وتوليد `bpf2go`
1. التأكد من إضافة مسار ثنائيات Go (`$(go env GOPATH)/bin`) إلى `PATH` في `~/.bashrc` أو `~/.profile` لتسهيل تشغيل أدوات Go:
   ```bash
   export PATH="$PATH:$(go env GOPATH)/bin"
   ```
2. تثبيت أداة `bpf2go` (أو استخدام `go run github.com/cilium/ebpf/cmd/bpf2go` مباشرة داخل `bpf/gen.go` لضمان تطابق الإصدار مع `go.mod` — وهو الأفضل لعدم الاعتماد على تثبيت عام).

---

### المرحلة 3: تهيئة المستودع وتوليد `vmlinux.h`
1. تهيئة مستودع Git وإضافة `.gitignore` خاص بملفات Go و الثنائيات (`bin/`, `*.db*`, ملفات الاختبار المؤقتة).
2. إنشاء هيكل المجلدات المبدئي (`cmd/`, `internal/`, `bpf/headers/`, `packaging/`).
3. توليد ملف `bpf/headers/vmlinux.h` من نواة النظام الحية:
   ```bash
   mkdir -p bpf/headers
   bpftool btf dump file /sys/kernel/btf/vmlinux format c > bpf/headers/vmlinux.h
   ```
4. تهيئة وحدة Go وإضافة الاعتمادات الأساسية:
   * `go mod init github.com/husam/netlog` (أو اسم المسار الذي يحدده المستخدم)
   * `github.com/cilium/ebpf`
   * `modernc.org/sqlite`
   * `github.com/BurntSushi/toml`
   * `github.com/spf13/cobra`

---

### المرحلة 4: تجهيز بيئة التشغيل والاختبار المحدودة الصلاحيات (Sandbox / Dev)
للتطوير والاختبار بدون المساس بمسارات النظام الإنتاجية (`/etc/netlog`, `/var/lib/netlog`) في البداية:
1. **اختبارات الوحدة:** تعمل بدون أي صلاحيات خاصة (`go test ./...`).
2. **اختبارات eBPF التكاملية (`-tags=integration`):**
   * إما تشغيل الاختبار مباشرة عبر `sudo -E go test -v -tags=integration ./bpf/...`
   * أو منح ملف الاختبار/الثنائي قدرات محددة مؤقتاً أثناء التطوير للتحقق من `NFR-04` (عدم الاعتماد على `root` كامل):
     ```bash
     sudo setcap cap_bpf,cap_perfmon,cap_dac_read_search+ep ./bin/netlogd
     ```
   * **ملاحظة نواة:** التحقق من قيمة `sysctl kernel.unprivileged_bpf_disabled` (عادةً `2` في Debian 13، ما يعني أن eBPF محصور بـ `CAP_BPF` + `CAP_PERFMON` أو `root` — وهو متوافق تماماً مع تصميم `NFR-04`).
3. **قاعدة البيانات المحلية للتطوير:** استخدام مسار مؤقت داخل مجلد المشروع أو `/tmp/netlog-dev/` (مستبعد في `.gitignore`)، وتأجيل إنشاء مستخدم/مجموعة النظام `netlog` ومسار `/var/lib/netlog` إلى **Task 10**.

---

## 3. البديل: مسار الحاوية المعزولة (الخيار ب: Docker Builder)

يتوفر `/usr/bin/docker` على النظام. إذا كنت لا ترغب بتثبيت `clang`/`llvm`/`golang` على النظام المضيف:
* يمكن استخدام صورة `golang:1.24-trixie` مع تثبيت `clang llvm bpftool libbpf-dev` داخل الحاوية لإنتاج ملفَي `bin/netlogd` و `bin/netlog` بوضع `CGO_ENABLED=0`.
* **القيد:** تشغيل واختبار برنامج eBPF الفعلي (`Task 2` و `Task 6` و `Task 11`) يجب أن يتم على النواة المضيفة (أو بحاوية `--privileged` / `--cap-add=BPF --cap-add=PERFMON` مرتبطة بـ `/sys/kernel/btf` و `/sys/kernel/debug`), لذا **الخيار أ (التثبيت المباشر على المضيف)** أسرع وأبسط بكثير لدورة التطوير والاختبار.

---

## 4. معايير التحقق من جاهزية البيئة (Verification Checklist)

بعد تنفيذ خطوات التجهيز، يجب أن تنجح الأوامر التالية جميعها بدون أخطاء:

| الفحص | الأمر | النتيجة المتوقعة |
|---|---|---|
| إصدار Go | `go version` | `go1.24.x` (أو أحدث) |
| ترجمة eBPF عبر Clang | `clang --version` | `Debian clang version 19.x` |
| توفر `llvm-strip` | `which llvm-strip` | `/usr/bin/llvm-strip` |
| أداة `bpftool` | `bpftool version` | `bpftool v7.5.0` أو أحدث |
| ترويسات `libbpf` | `ls /usr/include/bpf/bpf_helpers.h` | الملف موجود |
| توليد `vmlinux.h` | `head -n 5 bpf/headers/vmlinux.h` | يحتوي `#ifndef __VMLINUX_H__` |
| بناء Go بدون CGO | `CGO_ENABLED=0 go env CGO_ENABLED` | `0` |

---

## 5. خطة التراجع (Rollback)

في حال الرغبة بإزالة أدوات التطوير المضافة عبر `apt` بعد انتهاء العمل:
```bash
sudo apt-get remove --purge -y golang-go clang llvm bpftool libbpf-dev && sudo apt-get autoremove -y
```
وإذا تم منح `setcap` لثنائي محلي، يُزال عبر:
```bash
sudo setcap -r ./bin/netlogd
```
