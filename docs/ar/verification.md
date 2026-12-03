<div dir="rtl" align="right">

# التحقّق

[English](../verification.md) | **العربية**

تسجّل هذه الصفحة ما يُختبر، وكيف يُختبر، وما لا يُغطى. شُغّلت الأوامر في
2026-12-02 بـ Go 1.27.4 على linux/amd64، وHelm 4.3.0، وTerraform 1.15.9،
وPython 3.14.

## اختبارات الوحدة

```sh
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -race -count=1
gofmt -l .
```

تنجح الأوامر الخمسة كلها. لا يطبع `gofmt -l` شيئًا. ولا يبلّغ كاشف التسابق عن أي
تسابق بيانات. يشغّل `go test ./...` أربع حزم فيها اختبارات:

| الحزمة | دوال الاختبار | الحالات | ما يُغطى |
|---|---|---|---|
| `internal/controller` | 18 | 18 | النشر الأولي، والمواصفة غير الصالحة، وترقية canary، وتراجع canary، ومهلة حركة غير حاسمة، وانقطاع Prometheus، وcutover وتراجع blue/green، والحذف، ومهلة الدحرجة بحاويات غير جاهزة، وتعطيل التراجع، وإصدار متجاوَز، وحد السجل، وميزانية blue/green، والحذف أثناء إصدار، والقيم الافتراضية، وانحراف عملية النشر، وقسمة النسخ |
| `internal/metrics` | 5 | 5 | تحليل استجابة Prometheus، والنتيجة الفارغة، وأخطاء المنبع، وقوالب الاستعلام المخصصة، والقالب غير الصالح |
| `internal/otlpexport` | 2 | 2 | تصدير OTLP/HTTP JSON وأخطاء الجامع |
| `internal/slo` | 1 | 7 | اختبار جدولي بست ملاحظات: سليم، ومخالفة أخطاء، ومخالفة زمن استجابة، ومخالفتان معًا، وعند العتبة بالضبط، وحركة غير كافية |
| **المجموع** | **26** | **32** | |

تستخدم اختبارات المتحكّم `sigs.k8s.io/controller-runtime/pkg/client/fake`. تقدّم
الأداة ساعة وهمية، وتحقن عيّنات SLO عبر بديل `metrics.Source`، وتكتب حالة عملية
النشر يدويًا. لذا تتحقق الاختبارات من قرارات المتحكّم، لا من سلوك خادم API أو
متحكّم عمليات النشر.

## ما لا يغطيه envtest

لا مجموعة envtest. لا تُنزَّل ملفات `setup-envtest` الثنائية ولا تبدأ الاختبارات
خادم kube-apiserver أو etcd. ونتيجة لذلك، لا يُجرَّب ما يلي داخل العملية:

- التحقق من مخطط CRD وعلامات القيم الافتراضية والمورد الفرعي `status`.
- القبول، لأن Gravity لا خطاف لديه.
- متحكّم عمليات النشر الحقيقي الذي يضبط `readyReplicas` و`updatedReplicas` و
  `observedGeneration`.
- برمجة نقاط نهاية الخدمة وتوزيع kube-proxy.
- إزالة المُنهي النهائي أثناء حذف حقيقي، بما فيها جمع القمامة للكائنات المملوكة.

تغطي اختبارات المخطط وتشغيلات kind المسجّلة أجزاء من هذا الحد، لكنها ليست بديلًا
عن envtest أو مجموعة e2e.

## المخطط وTerraform والبيانات التعريفية

```sh
helm lint charts/gravity
helm template gravity charts/gravity --include-crds
./scripts/check-chart.sh
helm unittest charts/gravity
terraform -chdir=terraform fmt -check -recursive
terraform -chdir=terraform init -backend=false
terraform -chdir=terraform validate
python3 scripts/validate-manifests.py
```

النتائج على هذه الشجرة:

| الفحص | النتيجة |
|---|---|
| `helm lint` | فُحص مخطط 1، وفشل 0. الرسالة الوحيدة أن أيقونة مستحسنة. |
| `helm template` بالقيم الافتراضية | 6 كائنات، بما فيها CRD |
| `helm template` بكل مكوّن اختياري | 18 كائنًا |
| `./scripts/check-chart.sh` | نجح، مع تحققات على CRD وRBAC وعملية النشر والفحوص والمراقبات والتنبيهات وConfigMap الخاص بـ OTel وتركيب قاعدة Prometheus |
| `helm unittest charts/gravity` | 4 مجموعات، نجح 17 اختبارًا |
| `terraform fmt -check -recursive` | نجاح |
| `terraform init -backend=false` و`terraform validate` | نجاح |
| `python3 scripts/validate-manifests.py` | 8 ملفات YAML، ولوحة بـ 9 أقسام، و4 تنبيهات، وإعداد الجامع |

`promtool` غير مثبّت على هذا الجهاز، فلم يُشغَّل `promtool check rules` هنا. تشغّله
مهمة CI في حاوية `prom/prometheus:v2.55.1`.

## مسار التثبيت

مسار الوحدة `github.com/Sifr-Dev/Gravity`. الحزمة الجذرية الآن `package main`،
فينتج `go install .` المحلي ملفًا تنفيذيًا اسمه `Gravity`، والوسائط هي أعلام
المدير زائد أعلام controller-runtime وzap القياسية:

```text
Usage of .../Gravity:
  -health-probe-bind-address string
  -kubeconfig string
  -leader-elect
  -metrics-bind-address string
  -prometheus-timeout duration
  -zap-devel
  -zap-encoder value
  -zap-log-level value
  -zap-stacktrace-level value
  -zap-time-encoding value
```

الإصدار الحالي `v0.2.0` يتضمن الحزمة الجذرية. يحل
`go install github.com/Sifr-Dev/Gravity@latest` إلى `v0.2.0` ويبني الملف
التنفيذي `Gravity` من الأمر الجذري:

```sh
go install github.com/Sifr-Dev/Gravity@v0.2.0
```

المدير نفسه قابل للتثبيت أيضًا من الحزمة الفرعية الموسومة، فينتج ملفًا تنفيذيًا
اسمه `operator`:

```sh
go install github.com/Sifr-Dev/Gravity/cmd/operator@v0.2.0
```

## أدلة العنقود

الملفات في [`evidence/`](../../evidence/) مخرجات طرفية ملتقطة من عنقود kind.
أُنشئ العنقود بـ kind v0.33.0 و`kindest/node:v1.37.0`. فيه عقدة واحدة، وعمل
المشغّل بنسخة واحدة في `gravity-system`.

| النص | التاريخ | التشغيل |
|---|---|---|
| `cluster-info.txt` | 2026-11-28 | عنقود kind، والعقدة، وعملية نشر المشغّل، وخدمة المقاييس، وCRD |
| `deploy.txt` | 2026-11-28 | تحميل الصورة، وتثبيت المخطط، وتطبيق `GravityApp` للعيّنة، وأول دحرجة |
| `deploy-verified.txt` | 2026-11-29 | بناء صورة ثانٍ ونشرها، والترقية والتراجع |
| `demo.txt` | 2026-12-02 | الشجرة الحالية: ترقية من 1.0.0 إلى 2.0.0، ودحرجة 3.0.0 المعيبة، والتراجع، والأحداث، وسجل المشغّل، واستعلامات Prometheus |

استخدم تشغيل 2026-12-02 هذه الشجرة. بنى `./scripts/build-images.sh` صور المشغّل
وتطبيق العيّنة ومولّد الحمل، وحمّلها `./scripts/deploy-local.sh` في عنقود kind
القائم وطبّق المخطط و`GravityApp` للعيّنة، وأُعيد تشغيل عملية نشر المشغّل كي يعمل
الملف التنفيذي الجديد. وكانت القيم المقاسة:

- `demo.txt`، 2026-12-02: ذروة معدّل أخطاء canary 1.0000، وp99 995 ms، والتراجع
  إلى `gravity/sample-app:2.0.0`.
- `deploy-verified.txt`، 2026-11-29: ذروة معدّل أخطاء canary 0.8736، وp99 995 ms،
  والتراجع إلى `gravity/sample-app:2.0.0`.

أعاد التشغيل استخدام عنقود kind القائم. ولم ينشئ العنقود من الصفر.

## ما لم يُتحقق منه هنا

- نتائج GitHub Actions. يعرّف `.github/workflows/ci.yml` مهام Go وHelm
  وTerraform والبيانات التعريفية، لكن لا تشغيل سير عمل جزء من هذه المراجعة.
- إنشاء عنقود kind من الصفر. أعاد تشغيل 2026-12-02 استخدام عنقود `gravity`
  القائم.
- envtest والقبول وسلوك متحكّم عمليات النشر الحقيقي.
- انتخاب القائد متعدد النسخ. العلم موجود؛ وكل تشغيل مسجّل استخدم نسخة واحدة.
- Prometheus الإنتاجي وThanos وCortex والقراءة البعيدة.
- توقيع الصور وتوليد SBOM وفرض السياسات.
- سلوك PodDisruptionBudget وHPA وNetworkPolicy، لأن Gravity لا ينشئ أيا منها.
- مساري مقاييس وسجلات OTel من عبء العمل. يصدّر تطبيق العيّنة آثارًا؛ ويضم إعداد
  الجامع مساري مقاييس وسجلات، لكن العرض التجريبي لا يدفع مقاييس التطبيق أو سجلاته
  عبرهما.

## ذات صلة

- [Architecture](architecture.md)
- [Limits](limits.md)

</div>
