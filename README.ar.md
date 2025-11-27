<div dir="rtl" align="right">

# Gravity

**تسليم تدريجي مُقيَّد بـ SLO على Kubernetes: مشغّل (operator) بـ Go يُدحرج حمولة ويب بلا حالة عبر خطوات canary أو blue/green ويُرجعها تلقائيًا حين يتجاوز معدّل الأخطاء أو زمن الاستجابة بواباتِه.**

<img src="assets/negative-mark.svg" alt="Negative" width="64" height="64">

[English](README.md) | **العربية**

[![CI](https://github.com/Sifr-Dev/Gravity/actions/workflows/ci.yml/badge.svg)](https://github.com/Sifr-Dev/Gravity/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

## ما هو

Gravity مشغّل Kubernetes مبني بـ controller-runtime. مورد مخصّص `GravityApp`
يسمّي صورة وعدد نسخ وخطوات مرور وعتبات SLO يجب أن تصمد. فينشئ المشغّل عمليات
النشر (Deployments) والخدمات (Services)، ويقدّم خطوة canary خطوةً خطوة، ويستعلم
Prometheus قبل كل ترقية، ويعود إلى آخر صورة سليمة معروفة عندما تفشل البوابات.
ولا تُكتب الحالة إلا من الحالة الملاحَظة: فالإصدار لا يُبلَّغ `Healthy` قبل أن
تعمل كل حاوية على الصورة الجديدة.

يشحن المستودع الـ CRD، والمشغّل، ومخطط Helm (مع مراقبات Prometheus Operator
الاختيارية، وPrometheus محلي، وجامع OpenTelemetry)، ووحدة Terraform تُهيّئ عنقود
kind وإصدار Helm، وتنبيهات معدّل حرق SLO، ولوحة Grafana، وحمولة عرض مع نقطة
نهاية لحقن الأعطال.

## القدرات الحالية

مُنفَّذ ومُختبَر في هذا المستودع:

- **`GravityApp` CRD** — مواصفة للصورة، والنسخ، وخطوات canary، وبوابات SLO،
  وسياسة التراجع؛ وحالة فيها `phase` و`observedGeneration` والشروط وتقدّم الإصدار
  وتحليل كل إصدار والتاريخ وعدد التراجعات. راجع
  `charts/gravity/crds/gravityapp-crd.yaml` و`api/v1alpha1/gravityapp_types.go`.
- **مواءمة عمليات النشر والخدمات** — حمولات مستقرة ومرشَّحة مع فحوص الجاهزية
  والحياة، وتعليقات كشط Prometheus، وتسميات مميّزة لكل مسار، ومراجع مالك.
  راجع `internal/controller/gravityapp_controller.go`.
- **تقدّم canary** — خطوات عند 25/50/100% مع زمن مكوث قابل للضبط، وتقسيم مرور
  بنسبة النسخ، وتحليل Prometheus لكل خطوة.
- **تقدّم blue/green** — عملية نشر خضراء بالحجم الكامل، ثم تبديل محدَّد بمحدِّد
  خدمة مُقيَّد بـ SLO، ثم ترقية عملية النشر المستقرة.
- **تقييم SLO** — بوابات معدّل الأخطاء وزمن استجابة p99 تُستعلم من HTTP API الخاص
  بـ Prometheus، مع `minRequests` (غير حاسم تحت العتبة)، و`failureLimit` تجاوزات
  متتالية، ومهلة تحليل محدودة.
- **تراجع تلقائي** — يُحذف المرشَّح، ويعود المرور إلى النسخة المستقرة، ويُستعاد
  محدِّد الخدمة في blue/green، وتُسجَّل الصورة الفاشلة حتى لا يُعاد تجربتها إلى أن
  تتغيّر المواصفة.
- **فشل مغلق عند انقطاع الملاحظة** — خطأ Prometheus لا يرقّي إصدارًا أبدًا؛ ويبقى
  الإصدار موقوفًا حتى موعد التحليل، ثم يتراجع.
- **حالة صادقة** — شروط `Available` و`Progressing` و`SLOBreached` و`RolledBack`؛
  وطور الإصدار وخطوته؛ وآخر عيّنة بالقيم المقيسة؛ وتاريخ مراجعات بنتائج `promoted`
  / `rolledBack`.
- **مخطط Helm** — CRD، وRBAC، وعملية نشر المشغّل، وخدمة المقاييس، وServiceMonitor،
  وPodMonitor، وPrometheusRule، وPrometheus محلي بنسخة واحدة، وجامع
  OpenTelemetry. واختبارات المخطط في `scripts/check-chart.sh` (قائمة على assert)
  و`charts/gravity/tests/` (أجنحة helm-unittest).
- **وحدة Terraform** — عنقود kind، ومساحة أسماء، وإصدار Helm، وتحميل الصور. راجع
  `terraform/`.
- **أصول الملاحظة** — قواعد تسجيل، وأربعة تنبيهات، ولوحة Grafana بتسع لوحات، وخط
  أنابيب جامع للآثار والمقاييس والسجلات.
- **حمولة عرض** — خدمة Go HTTP مُجهَّزة بمقاييس Prometheus، وتصدير آثار OTLP/HTTP،
  ونقطة `/inject` للحقن، مع مولّد حمل يستخدمه عرض التراجع.

## البنية

```mermaid
flowchart LR
    user[Engineer] -->|kubectl apply GravityApp| api[Kubernetes API]
    api -->|watch| op[Gravity operator]
    op -->|create / update| stable[Deployment app-stable]
    op -->|create / update| candidate[Deployment app-canary or app-green]
    op -->|selector / replica ratio| svc[Service app]
    svc --> load[loadgen]
    stable -->|/metrics| prom[(Prometheus)]
    candidate -->|/metrics| prom
    op -->|PromQL: error rate, p99| prom
    op -->|status subresource| api
    stable -->|OTLP/HTTP traces| otel[OTel Collector]
    candidate -->|OTLP/HTTP traces| otel
```

حلقة المواءمة، لكل إصدار:

1. تأكيد وجود عملية النشر المستقرة والخدمات.
2. عند صورة جديدة، إنشاء عملية نشر المرشَّح عند وزن الخطوة الأولى.
3. انتظار جاهزية حاويات المرشَّح، والمكوث لمدة توقف الخطوة، ثم استعلام Prometheus
   عن مسار المرشَّح.
4. نجاح → تقدّم؛ تجاوز `failureLimit` مرة أو تجاوز مهلة التحليل → تراجع؛ غير حاسم
   → عيّنة أخرى.
5. بعد الخطوة الأخيرة، تحديث عملية النشر المستقرة وانتظار كل الحاويات على القالب
   الجديد قبل الإبلاغ `Healthy`.

## البدء السريع (kind)

المتطلبات المسبقة: Docker (أو Podman)، و`kind`، و`kubectl`، و`helm` 3.14+، وGo
1.23+.

```bash
make images                 # build operator, sample app (1.0.0, 2.0.0, faulty 3.0.0), loadgen
./scripts/kind-up.sh        # create the "gravity" kind cluster
./scripts/deploy-local.sh   # helm install + local Prometheus + loadgen + sample GravityApp
kubectl get gravityapps -w  # phase, weight, rollbacks
```

تشغيل عرض الفشل:

```bash
./scripts/demo.sh | tee evidence/demo.txt
```

يرقّي السكربت `sample-app:2.0.0`، ثم يدحرج `sample-app:3.0.0` (مبنية بمعدّل 5xx
قدره 90% وزمن استجابة 700 ms). فيتجاوز تحليل canary البوابتين ويتراجع Gravity إلى
النسخة السابقة.

النسخة اليدوية من التدفّق نفسه:

```bash
kubectl patch gravityapp sample --type=merge \
  -p '{"spec":{"image":"gravity/sample-app:2.0.0"}}'
kubectl get gapp sample -o jsonpath='{.status.phase} {.status.candidateWeight}{"\n"}'

kubectl patch gravityapp sample --type=merge \
  -p '{"spec":{"image":"gravity/sample-app:3.0.0"}}'
kubectl wait --for=condition=RolledBack=true gapp/sample --timeout=300s
kubectl get gapp sample -o jsonpath='{.status.phase}{"\n"}{.status.lastFailureReason}{"\n"}'
```

## التحقق

أوامر شُغِّلت على هذا الجهاز (Arch Linux، النواة 7.3.4، Go 1.27.4، Helm 4.3.2،
Terraform 1.17.2، kind 0.33.0، kubectl 1.37.3، Kubernetes v1.37.0):

| الفحص | الأمر | النتيجة المرصودة |
|---|---|---|
| التنسيق | `gofmt -l .` | لا مخرجات |
| Vet | `go vet ./...` | نجاح |
| البناء | `go build ./...` | نجاح |
| الاختبارات الوحدوية | `go test ./... -count=1` | 4 حزم ناجحة؛ 26 دالة اختبار، 32 حالة |
| كاشف التسابق | `go test ./... -race -count=1` | 4 حزم ناجحة |
| فحص المخطط | `helm lint charts/gravity` | مخطط واحد مفحوص، 0 فشل |
| تصيير المخطط | `helm template gravity charts/gravity --include-crds` | 6 كائنات؛ 18 مع كل مكوّن |
| تأكيدات المخطط | `./scripts/check-chart.sh` | نجاح: 17 حالة helm-unittest، و3 أنماط تصيير |
| اختبارات المخطط الوحدوية | `helm unittest charts/gravity` | 4 أجنحة، 17 اختبارًا ناجحًا |
| تنسيق Terraform | `terraform -chdir=terraform fmt -check -recursive` | نجاح |
| تحقق Terraform | `terraform -chdir=terraform validate` | نجاح |
| البيانات التعريفية | `python3 scripts/validate-manifests.py` | 8 ملفات YAML، و9 لوحات، و4 تنبيهات |
| قواعد Prometheus | `promtool check rules observability/prometheus/rules.yaml` | SUCCESS: 6 rules found |
| إعداد Prometheus | `promtool check config` على `prometheus.yml` المُصيَّر من المخطط | صالح، ملف قواعد واحد، 6 قواعد |
| استعلامات اللوحة | كل تعبير لوحة قُيِّم على Prometheus 2.55.1 | 8/8 محلَّل، 0 أخطاء |
| جامع OTel | `otelcol-contrib validate` على الإعدادين المستقل والمُصيَّر | كلاهما صالح (v0.111.0) |
| نشر العنقود | `./scripts/deploy-local.sh` | kind v1.37.0، المشغّل 1/1، التطبيق Healthy 4/4 |
| ترقية canary | `./scripts/demo.sh` | 1.0.0 → 2.0.0 عبر خطوات 25/50/100% |
| تراجع SLO | `./scripts/demo.sh` | 3.0.0 تراجعت عند 84.2% أخطاء / 995 ms p99 |

المخرجات الخام في [`evidence/`](evidence/): `local-verify.txt` (فحوص سلسلة
الأدوات)، و`cluster-info.txt` (العنقود والمشغّل)، و`deploy.txt` (تثبيت Helm وأول
دحرجة)، و`demo.txt` (ترقية canary، وتجاوز SLO المُجبَر، والتراجع، وقياسات
Prometheus).

### دليل النشر

> **الحالة:** النشر **مُتحقَّق منه على المضيف الحالي** بعد ترقية النظام. حُلّ
> تعارض النواة/الوحدة السابق بإعادة التشغيل إلى `7.3.6-zen1-1-zen`؛ ويُحفظ نصّ
> العائق القديم في
> [`evidence/environment-blocker.txt`](evidence/environment-blocker.txt).
> في 2025-01-06، مع Docker 29.10.1، وkind وkubectl مثبَّتَين، أُعيد بناء الصور،
> وحُمِّلت في عنقود `kind-gravity`، وثُبِّت المخطط، ونُشرت حمولة العرض، والتقط
> `./scripts/demo.sh` ترقية حقيقية إلى 2.0.0 تلتها تراجع مُقيَّد بـ SLO للنسخة
> المعطوبة 3.0.0. والنصّ الحرفي هو
> [`evidence/deploy-verified.txt`](evidence/deploy-verified.txt): شرط التراجع
> `RolledBack`، وتراجعان، ونسبة أخطاء canary القصوى 0.876 / p99 0.995 من
> Prometheus. وكل الفحوص غير العنقودية تنجح أيضًا على هذا المضيف.

أُنشئ العنقود بـ `kind` باستخدام Docker 29.10.1 وصورة `kindest/node:v1.37.0`.
وعمل المشغّل بنسخة واحدة.

دحرجة سليمة للنسخة الأولى:

```text
NAME     PHASE     STABLE                     TARGET   WEIGHT   ROLLBACKS   AGE
sample   Healthy   gravity/sample-app:1.0.0                                 4s
deployment.apps/sample-stable   4/4   4   4
```

الترقية إلى `2.0.0` (بوابة الخطوة 1: `within SLO ... p99 5.0ms ... over 192
requests`، وبوابة الخطوة 2 فوق 380 طلبًا، ثم `ReleasePromoted`):

```text
sample   Healthy   gravity/sample-app:2.0.0                                 90s
sample-stable   4/4   4   4
```

دحرجة `3.0.0` المعطوبة والتراجع الناتج:

```text
phase: Degraded
stableImage: gravity/sample-app:2.0.0
rollbackCount: 1
lastAnalysis:
  errorRate: 0.8421052631578947
  latencyP99Ms: 995.0000000000001
  requests: 45.1098
  track: canary
  passed: false
lastFailureReason: 'SLO breach: error rate 0.8421 exceeds threshold 0.1000; p99
  latency 995.0ms exceeds threshold 400.0ms'
conditions:
- type: SLOBreached   status: "True"  reason: AnalysisFailed
- type: RolledBack    status: "True"  reason: AutomaticRollback
history:
- image: gravity/sample-app:3.0.0  outcome: rolledBack
- image: gravity/sample-app:2.0.0  outcome: promoted
```

قياسات canary القصوى من Prometheus داخل العنقود على الإصدار الفاشل: نسبة أخطاء
`0.8421`، وp99 `0.995s`؛ ولم تُلاحَظ أي سلسلة 5xx مستقرة. وأُزيلت عملية نشر canary
وعادت الخدمة إلى أربع حاويات `2.0.0`.

## خريطة المستودع

```text
api/v1alpha1/                 GravityApp types and deepcopy
cmd/operator/                 manager entrypoint
cmd/sample-app/               instrumented demo workload with fault injection
cmd/loadgen/                  fixed-rate HTTP load generator
internal/controller/          reconcile, canary/blue-green state machine, rollback
internal/metrics/             Prometheus HTTP API client and query templates
internal/slo/                 pure SLO gate evaluation
internal/otlpexport/          OTLP/HTTP JSON span exporter
charts/gravity/               Helm chart: CRD, RBAC, operator, monitoring, OTel
observability/                Prometheus rules, Grafana dashboard, collector config
terraform/                    kind + namespace + Helm release module
examples/sample-app/          GravityApp and loadgen manifests
scripts/                      build, deploy, demo and verification scripts
evidence/                     real command output from the local cluster
```

## كيف تعمل بوابات SLO

كل عيّنة تستعلم ثلاثة تعبيرات PromQL مقابل تسمية مسار المرشَّح (`stable` أو
`canary` أو `green`):

- `gravity_http_requests_total{code=~"5.."}` / كل الطلبات → معدّل الأخطاء،
- `histogram_quantile(0.99, ... gravity_http_request_duration_seconds_bucket)`
  → زمن استجابة p99 بالمللي ثانية،
- `increase(...)` → حجم الطلبات لفحص `minRequests`.

تكون العيّنة **غير حاسمة** تحت `minRequests`، و**ناجحة** عندما تكون القيمتان داخل
عتبتيهما، و**متجاوزة** فيما عدا ذلك. و`failureLimit` تجاوزات متتالية تُطلق التراجع؛
وعيّنة ناجحة واحدة تُصفّر العدّاد. والاستعلامات قابلة للتجاوز لكل تطبيق عبر
`spec.slo.queries`.

## القيود

- **أوزان مرور تقريبية.** يُقسَّم مرور canary بنسبة النسخ خلف خدمة واحدة، لا عبر
  وكيل أو service mesh. والأوزان إرشادية؛ ومع `replicas: 1` لا يُنشأ أي مرشَّح
  (فالتقسيم يحمي الحاوية المستقرة)، ومع أعداد نسخ صغيرة تكون الحبيبية خشنة.
  والتوجيه بالنسبة المئوية الدقيقة، وألفة الترويسة/الكوكي، والتقسيم لكل طلب غير
  مُنفَّذة.
- **خلفية مقاييس واحدة.** لا يُنفَّذ إلا Prometheus عبر HTTP API. فلا استعلام
  متعدد العناقيد، ولا دعم قراءة بعيدة لـ Thanos/Cortex، ولا مقارنة أساس مقاييس بين
  المستقر وcanary تتجاوز الاستعلام لكل مسار.
- **لا خطّاف تحقّق عند القبول (admission webhook).** الافتراضيات الموصوفة في الـ
  CRD يطبّقها المشغّل، لا خادم الـ API؛ و`kubectl get -o yaml` يُظهر قيم المستخدم،
  بينما تعكس الحالة القيم الفعّالة. والمواصفات غير الصالحة تُبلَّغ في الحالة بدل
  رفضها عند القبول.
- **الـ CRD والنسخ العميق (deepcopy) مُصانة يدويًا.** كُتبت لتطابق أنواع Go
  وتغطّيها الاختبارات، لكن `controller-gen` لا يعيد توليدها في هذه البيئة.
- **المشغّل على نطاق العنقود.** RBAC والمراقبة على مستوى العنقود؛ ولا وضع محدود
  بمساحة أسماء. وانتخاب القائد موجود لكنه جُرِّب بنسخة واحدة فقط.
- **لا Prometheus عالي التوافر.** Prometheus المُضمَّن بنسخة واحدة مع `emptyDir`؛
  وهو للتقييم المحلي، لا للإنتاج.
- **نطاق OpenTelemetry.** تطبيق العرض يصدّر آثارًا (OTLP/HTTP JSON) وسجلات مُهيكلة
  تحمل معرّفات الأثر. أما المشغّل نفسه فلا يُصدر آثار OTel؛ ومقاييسه هي مقاييس
  Prometheus في controller-runtime. وخطوط مقاييس/سجلات OTLP في الجامع مُهيَّأة لكن
  العرض لا يدفع سجلات أو مقاييس التطبيق عبرها.
- **لا e2e بـ envtest.** تستخدم الاختبارات الوحدوية العميل الوهمي (fake client).
  ولم تُنزَّل ملفات binaries لطائرة التحكّم (`setup-envtest`)، فسلوك القبول/الافتراض
  وسلوك متحكّم النشر غير مُختبَرَين داخل العملية.
- **حقن عطل في العرض.** نقطة `/inject` وصورة `3.0.0` المعطوبة أدوات اختبار بلا
  مصادقة، متعمَّدة. لا تعرّضها أبدًا.
- **لا يُنشأ PodDisruptionBudget ولا HPA ولا سياسة شبكة** للحمولات.

## خطة العمل (غير مُنفَّذة)

- تقسيم مرور دقيق عبر موجّه خفيف أو Gateway API.
- تحليل مقارن بين المستقر وcanary وبوابة معدّل حرق متعددة النوافذ.
- خطّاف تحقّق للإدخال وافتراضيات على جانب الخادم.
- تشغيل محدود بمساحة أسماء وانتخاب قائد متعدد النسخ مُختبَر.
- فحص تلقائي لإعادة توليد `controller-gen` في CI.
- خطوط مقاييس/سجلات OTel من الحمولة وآثار المشغّل.
- اختبارات e2e بـ envtest ومهمة GitHub Actions قائمة على kind.
- توقيع الصور، وتوليد SBOM، وفرض السياسات.

## الترخيص

MIT — راجع [LICENSE](LICENSE).

[النسخة الإنجليزية](README.md)

</div>
