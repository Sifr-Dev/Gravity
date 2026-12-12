<div dir="rtl" align="right">

<p align="center"><img src="assets/brand/product.svg" alt="Gravity" width="64" height="64"></p>

# Gravity

[English](README.md) | **العربية**

Gravity مشغّل Kubernetes لتطبيقات ويب عديمة الحالة. تُعلن مورد `GravityApp`
يحمل الصورة وعدد النسخ وخطوات حركة المرور وحدود SLO. ينشئ المشغّل عمليات النشر
والخدمات، ويحرّك canary خطوة بخطوة، ويقرأ معدّل الأخطاء وزمن الاستجابة p99 من
Prometheus قبل كل ترقية، ويعود إلى آخر صورة اجتازت البوابات عند فشل أي منها.

[![CI](https://github.com/Sifr-Dev/Gravity/actions/workflows/ci.yml/badge.svg)](https://github.com/Sifr-Dev/Gravity/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

هو موجَّه لفرق المنصّات وSRE التي تشغّل Prometheus بالفعل وتريد دحرجة محكومة على
عنقود Kubernetes واحد دون شبكة خدمات. وهو ليس موجّهًا لحركة المرور، ولا متحكّمًا
بعناقيد متعددة، ولا بديلًا عن Argo Rollouts.

يحتاج إلى Kubernetes 1.27 أو أحدث وإلى Prometheus. ويحتاج البناء إلى Go 1.23 أو
أحدث. ويحتاج التدفّق المحلي إلى Docker أو Podman، وkind، وkubectl، وHelm 3.14 أو
أحدث.

## ضمان السلامة

لا يُبلغ Gravity عن إصدار بأنه `Healthy` قبل أن يكون العنقود قد شغّله فعلًا، ولا
يرقّي إصدارًا لم تجتزه بواباته. للضمان أربعة أجزاء، وكل جزء مفروض في حلقة
المواءمة داخل `internal/controller/gravityapp_controller.go`:

1. **البوابة تنجح بالدليل.** في كل خطوة canary تحمل `analysis: true`، وعند بوابة
   blue/green، يستعلم المشغّل Prometheus عن مسار المرشَّح ويشترط
   `error rate <= errorRateThreshold` و`p99 <= latencyP99ThresholdMs` و
   `requests >= minRequests`. والعيّنة التي تقل عن `minRequests` غير حاسمة: لا
   تنجح ولا تفشل، وتستمر الخطوة في أخذ العيّنات حتى مهلة التحليل.
2. **عطل المراقبة ليس نجاحًا.** إذا أعاد Prometheus خطأً أو انتهت المهلة أو
   أعاد أكثر من سلسلة مجمّعة واحدة، يبقى الإصدار موقوفًا. وعندما تنتهي مهلة
   التحليل دون عيّنة ناجحة حاسمة، يتراجع Gravity. ولا يوجد مسار من استعلام فاشل
   إلى ترقية.
3. **الترقية تُلاحَظ ولا تُفترض.** بعد الخطوة الأخيرة تُحدَّث عملية النشر المستقرة
   إلى الصورة الجديدة. ولا تُكتب `Healthy` إلا عندما يكون
   `readyReplicas >= replicas` و`updatedReplicas >= replicas` و
   `observedGeneration` لعملية النشر مطابقًا لجيلها. وإلى أن يتحقق ذلك يبقى الطور
   `Progressing` حتى لو كانت الحاويات القديمة ما تزال تخدم.
4. **التراجع دائم.** تجاوز `failureLimit` لعيّنات فاشلة متتالية، أو انتهاء مهلة
   التحليل، أو استنفاد ميزانية الدحرجة، يستدعي مسار التراجع نفسه: تُحذف عملية نشر
   canary أو green، وتُعاد عملية النشر المستقرة إلى آخر صورة سليمة، ويُستعاد
   محدِّد خدمة blue/green إلى `stable`، وتُكتب الصورة الفاشلة في
   `status.lastFailedImage`. ولن تعيد المواءمة التالية بالمواصفة نفسها تجربة
   تلك الصورة؛ فالصورة الجديدة أو تغيير المواصفة يبدأ إصدارًا جديدًا.

استثناء واحد مقصود: خطوة canary ذات `analysis: false` هي خطوة مرور لا بوابة.
والخطوة الأخيرة الافتراضية عند 100% بلا تحليل. اجعل `analysis: true` على تلك
الخطوة إذا كان لا بد من اختبار آخر انتقال مرور قبل تحديث عملية النشر المستقرة.

## التثبيت

يُوزَّع Gravity عبر وحدة Go لا عبر سجل حزم. مع Go 1.23 أو أحدث:

```sh
go install github.com/Sifr-Dev/Gravity@latest
```

يبني Go جذر الوحدة، لذا يكون اسم الملف التنفيذي `Gravity`. ويقرأ المدير العنقود
من `-kubeconfig` أو `KUBECONFIG` أو الإعداد داخل العنقود. ويحتاج إلى مورد
`GravityApp` وإلى قواعد RBAC من المخطط.

ولتثبيت الحزمة الكاملة على عنقود، بما فيها CRD وRBAC وعملية نشر المشغّل وخدمة
المقاييس والمراقبة الاختيارية:

```sh
helm install gravity ./charts/gravity --namespace gravity-system --create-namespace
```

ويستطيع المخطط تشغيل Prometheus بنسخة واحدة وجامع OpenTelemetry للتقييم المحلي.

شغّل مديرًا واحدًا لكل عنقود: إما ملف `go install` التنفيذي مع تطبيق CRD
وRBAC، وإما عملية نشر المشغّل في المخطط. وجود مديرين يوائم موردي `GravityApp`
نفسها يؤدي إلى تنازعهما على عمليات النشر نفسها.

**حالة الإصدار.** الإصدار الحالي هو `v0.2.0`، وهو يتضمّن الأمر الجذري، لذا
يثبّت الوسم و`@latest` مديرًا قابلًا للتشغيل:

```sh
go install github.com/Sifr-Dev/Gravity@v0.2.0
```

واسم الملف التنفيذي الناتج `Gravity`، ويطبع `gravity-operator --version`
القيمة `v0.2.0` في بناءات الحزم والإصدار.

## البدء السريع

التدفّق المحلي يبني المشغّل وصور العرض، وينشئ عنقود kind، ويثبّت المخطط مع
Prometheus المضمّن، ويطبّق مولّد الحمل، ويطبّق مورد `GravityApp` هذا:

```sh
make images
./scripts/kind-up.sh
./scripts/deploy-local.sh
```

البيان أدناه هو نفسه في [`examples/sample-app/app.yaml`](examples/sample-app/app.yaml)
وهو الذي يطبّقه `deploy-local.sh`:

```yaml
apiVersion: gravity.sifr.dev/v1alpha1
kind: GravityApp
metadata:
  name: sample
  namespace: default
  labels:
    app.kubernetes.io/part-of: gravity-demo
spec:
  image: gravity/sample-app:1.0.0
  replicas: 4
  port: 8080
  servicePort: 80
  strategy: canary
  canary:
    steps:
      - weight: 25
        pause: 20s
        analysis: true
      - weight: 50
        pause: 20s
        analysis: true
      - weight: 100
        pause: 10s
        analysis: false
  slo:
    provider: prometheus
    endpoint: http://gravity-prometheus.gravity-system.svc:9090
    window: 20s
    minRequests: 20
    failureLimit: 2
    errorRateThreshold: 0.10
    latencyP99ThresholdMs: 400
    analysisInterval: 5s
    analysisTimeout: 90s
  rollbackOnFailure: true
  historyLimit: 10
```

راقب الدحرجة:

```sh
kubectl get gravityapps -w
```

ثم رقِّ نسخة سليمة، وبعدها دحرج النسخة المعيبة:

```sh
kubectl patch gravityapp sample --type=merge \
  -p '{"spec":{"image":"gravity/sample-app:2.0.0"}}'
kubectl wait --for=jsonpath='{.status.targetImage}'=gravity/sample-app:2.0.0 \
  gapp/sample --timeout=60s
kubectl wait --for=condition=Progressing=false gapp/sample --timeout=300s

kubectl patch gravityapp sample --type=merge \
  -p '{"spec":{"image":"gravity/sample-app:3.0.0"}}'
kubectl wait --for=jsonpath='{.status.targetImage}'=gravity/sample-app:3.0.0 \
  gapp/sample --timeout=60s
kubectl wait --for=condition=RolledBack=true gapp/sample --timeout=300s
kubectl get gapp sample -o jsonpath='{.status.phase}{"\n"}{.status.lastFailureReason}{"\n"}'
```

بُنيت `sample-app:3.0.0` بمعدّل 5xx قدره 90% وبزيادة 700 ms في زمن الاستجابة.
فتتجاوز بوابة canary الحدّين ويعيد Gravity الخدمة إلى `sample-app:2.0.0`.

### ما شُغّل فعلًا

البيان أعلاه هو الذي طبّقه `deploy-local.sh` في النصوص المحفوظة في
[`evidence/`](evidence/). وفي 2025-01-06 بُنيت هذه الشجرة، وحُمِّلت في عنقود
kind v1.37.0 الموجود، وأُعيد تشغيل عملية نشر المشغّل. اجتازت ترقية 2.0.0 بوابتي
25% و50%، ثم تجاوزت دحرجة 3.0.0 المعيبة البوابتين وتراجعت إلى 2.0.0 عند معدّل
أخطاء 1.0000 وp99 قدره 995 ms. والنصّ الكامل في `evidence/demo.txt`. أما نصوص
النشر والتراجع الأقدم فهي `evidence/deploy.txt` و`evidence/deploy-verified.txt`.

للعنقود عقدة واحدة. وعمل المشغّل بنسخة واحدة. واستخدم المخطط Prometheus المضمّن
بنسخة واحدة، وعمل مولّد الحمل في مساحة الأسماء `default`.

## كيف يعمل

يتحوّل `GravityApp` إلى عملية نشر وخدمة مستقرتين، وإلى عملية نشر canary أو green
أثناء الإصدار. ويُقسَّم المرور بنسبة النسخ خلف خدمة واحدة، لذا فالأوزان تقريبية.
ويملك المشغّل عمليتي النشر والخدمة، ويكتب الحالة من حالة لاحظها فقط.

```mermaid
flowchart LR
    user[مهندس] -->|kubectl apply GravityApp| api[واجهة Kubernetes]
    api -->|watch| op[مشغّل Gravity]
    op -->|create / update| stable[النشر app-stable]
    op -->|create / update| candidate[النشر app-canary أو app-green]
    op -->|selector / replica ratio| svc[الخدمة app]
    svc --> load[loadgen أو المستخدمون]
    stable -->|/metrics| prom[(Prometheus)]
    candidate -->|/metrics| prom
    op -->|PromQL: معدّل الأخطاء، p99| prom
    op -->|مورد الحالة الفرعي| api
```

الحلقة الكاملة وآلة الحالة ومُشغِّل التراجع في
[`docs/architecture.md`](docs/architecture.md). والمستندات نفسها بالعربية في
[`docs/ar/`](docs/ar/).

## التحقق

شُغّل على هذه الشجرة في 2025-01-06:

| الفحص | الأمر | النتيجة |
|---|---|---|
| البناء | `go build ./...` | نجاح |
| Vet | `go vet ./...` | نجاح |
| اختبارات الوحدة | `go test ./... -count=1` | 4 حزم فيها اختبارات، 26 دالة اختبار، 32 حالة |
| كاشف التسابق | `go test ./... -race -count=1` | نجاح |
| التنسيق | `gofmt -l .` | لا مخرجات |
| تأكيدات المخطط | `./scripts/check-chart.sh` | 6 كائنات افتراضية، 18 مع كل مكوّن |
| اختبارات المخطط | `helm unittest charts/gravity` | 4 أجنحة، 17 اختبارًا |
| Terraform | `terraform -chdir=terraform fmt -check -recursive` و`terraform -chdir=terraform validate` | نجاح |
| البيانات | `python3 scripts/validate-manifests.py` | 8 ملفات YAML، 9 لوحات، 4 تنبيهات |
| عرض العنقود | `./scripts/demo.sh` | ترقية 2.0.0؛ وتراجع 3.0.0 عند 1.0000 أخطاء و995 ms لـ p99 |

تستخدم الاختبارات العميل الوهمي في controller-runtime. ولا توجد حزمة envtest، لذا
لا يُختبر القبول ولا الافتراضيات ولا متحكّم النشر الحقيقي داخل العملية. والتغطية
وأدلة العنقود والفحوص التي لم تُشغَّل في
[`docs/verification.md`](docs/verification.md).

## القيود

- أوزان canary نسب نسخ خلف خدمة واحدة. وهي تقريبية، و`replicas: 1` لا يُنشئ
  canary.
- Prometheus هو مصدر المقاييس الوحيد. والسلسلة المفقودة تُفسَّر بصفر طلبات وتبقى
  غير حاسمة.
- يراقب المشغّل عنقودًا واحدًا بـ RBAC على مستوى العنقود. ولا يوجد وضع محدود
  بمساحة أسماء ولا استعلام متعدد العناقيد.
- الخطوة الأخيرة في canary لا تنفّذ تحليلًا افتراضيًا. اشترطها صراحة إذا كان لا
  بد من اختبار آخر انتقال مرور.
- التراجع يعيد الحالة المطلوبة ويحذف المرشَّح. ولا يضمن سعة فورية أثناء إعادة
  تشغيل الحاويات المستقرة.
- لا يُنشأ خطّاف قبول ولا PodDisruptionBudget ولا HPA ولا NetworkPolicy ولا توقيع
  صور.

القائمة الكاملة في [`docs/limits.md`](docs/limits.md).

## خريطة المستودع

```text
main.go                       الأمر الجذري الذي يثبّته `go install`
cmd/operator/                 نقطة دخول الحاوية، المدير نفسه
cmd/sample-app/               حمولة عرض مُجهَّزة مع حقن أعطال
cmd/loadgen/                  مولّد حمل HTTP بمعدّل ثابت
api/v1alpha1/                 أنواع GravityApp والنسخ العميق
internal/controller/          حلقة المواءمة وآلة حالة canary وblue/green والتراجع
internal/operator/            بناء المدير المشترك بين نقطتي الدخول
internal/metrics/             عميل HTTP API لـ Prometheus وقوالب الاستعلام
internal/slo/                 تقييم بوابات SLO في دوال نقية
internal/otlpexport/          مصدّر آثار OTLP/HTTP بصيغة JSON
charts/gravity/               مخطط Helm: CRD وRBAC والمشغّل والمراقبة وOTel
observability/                قواعد Prometheus ولوحة Grafana وإعداد الجامع
terraform/                    وحدة kind ومساحة الأسماء وإصدار Helm
examples/sample-app/          بيانات GravityApp وloadgen
scripts/                      سكربتات البناء والنشر والعرض والتحقق
evidence/                     نصوص العنقود
docs/                         البنية والتحقق والقيود
```

<p align="center"><picture><source media="(prefers-color-scheme: light)" srcset="assets/brand/lockup-horizontal-light.svg"><img src="assets/brand/lockup-horizontal-dark.svg" alt="Sifr" width="240"></picture><br><sub><a href="https://sifr.is-a.dev/p/gravity/">Gravity</a> · part of <a href="https://sifr.is-a.dev">Sifr</a> · <a href="assets/brand/README.md">Brand assets</a></sub></p>

## الترخيص

MIT. راجع [LICENSE](LICENSE).

[النسخة الإنجليزية](README.md)

</div>
