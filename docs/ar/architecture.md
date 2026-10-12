<div dir="rtl" align="right">

# البنية

[English](../architecture.md) | **العربية**

Gravity مشغّل مبني على controller-runtime. يسمّي مورد `GravityApp` واحد صورة HTTP
عديمة الحالة وقواعد إصدارها. يملك المشغّل عملية نشر وخدمة مستقرتين، وينشئ عملية
نشر ثانية أثناء إصدار جارٍ، ويبوّب الترقية على عيّنات تُقرأ من Prometheus.

## الكائنات

لمورد `GravityApp` اسمه `sample`:

| الكائن | المالك | الغرض |
|---|---|---|
| `Deployment/sample-stable` | Gravity | الإصدار الذي يخدم حركة الإنتاج |
| `Deployment/sample-canary` | Gravity | المرشَّح أثناء إصدار canary |
| `Deployment/sample-green` | Gravity | المرشَّح أثناء إصدار blue/green |
| `Service/sample` | Gravity | الخدمة التي يناديها المستخدمون؛ تختار كل مسار بـ `gravity.sifr.dev/app` |
| `Service/sample-stable` | Gravity | وصول مباشر إلى المسار المستقر |
| `Service/sample-canary` | Gravity | وصول مباشر إلى مسار canary |

يحمل كل عبء عمل `gravity.sifr.dev/app` و`gravity.sifr.dev/track` و
`gravity.sifr.dev/managed=true` و`app.kubernetes.io/name` و
`app.kubernetes.io/managed-by=gravity`. وتُوسم الحاويات لجمع Prometheus على منفذ
التطبيق. تستلم الحاوية `GRAVITY_APP` و`GRAVITY_NAMESPACE` و`GRAVITY_TRACK` و
`GRAVITY_VERSION`؛ ويستخدم تطبيق العيّنة المرفق تلك القيم لتسميات مقاييسه.

مورد CRD هو `gravityapps.gravity.sifr.dev`، الإصدار `v1alpha1`، ضمن نطاق أسماء،
مع المورد الفرعي `status` والأسماء المختصرة `gapp` و`gravity`.

## حلقة المواءمة

يضيف `Reconcile` مُنهيًا نهائيًا، ويستدعي آلة الحالة، ثم يرقّع المورد الفرعي
`status` فقط عندما تتغير الحالة. الرقعة دمج من النسخة المأخوذة قبل تشغيل آلة
الحالة، فلا تُرسل الحقول غير المتغيرة.

تشغّل آلة الحالة هذه الفحوص بالترتيب:

1. يطبّق `spec.Effective()` القيم الافتراضية في الذاكرة. ويرفض `spec.Validate()`
   صورة فارغة، أو أقل من نسخة واحدة، أو استراتيجية مجهولة، أو منافذ غير صالحة،
   أو وزن canary متناقصًا، أو عتبة خطأ خارج النطاق، أو `failureLimit` أقل من
   واحد، أو نافذة غير موجبة. المواصفة غير الصالحة تضبط الطور `Failed` ولا تكتب
   أي عبء عمل.
2. تُنشأ الخدمات أو تُوطَّن قبل أي عملية نشر.
3. مع غياب `status.stableImage`، يُنشر الإصدار الأول مستقرًا ويصبح `Healthy`
   عندما يكون `readyReplicas >= replicas`.
4. مع وجود إصدار في `status.release`، تعمل آلة حالة الإصدار.
5. مع `status.stableImage != spec.image`، يبدأ إصدار جديد، إلا إذا كان
   `spec.image` يساوي `status.lastFailedImage`؛ فتبقى تلك الصورة في `Degraded`
   حتى تتغير المواصفة.
6. وإلا توطّن الحالة المستقرة عملية النشر المستقرة، وتزيل عمليات نشر canary
   وgreen المتبقية، وتعلن `Healthy` عندما تكون كل نسخة مستقرة جاهزة.

تقارن مواءمة عملية النشر الحقول التي يملكها Gravity: الصورة وسياسة السحب والمنافذ
والبيئة والموارد ومعالجات الفحص والتسميات ووسوم الجمع. وتدمج الحاوية الأولى حقلًا
بحقل بدل استبدال قالب الحاويات، فتبقى الحاويات الجانبية الإضافية في مكانها.

## آلة حالة الإصدار

### Canary

```
startRelease
  -> Pausing (step 1, weight from spec)
       wait for candidate pods, then dwell for step.pause
  -> Analyzing (if step.analysis)
       sample Prometheus every slo.analysisInterval
       pass -> advanceStep
       breach -> count; at failureLimit -> failRelease
       inconclusive -> keep sampling until analysisDeadline
  -> Pausing (next step)
  ...
  -> Promoting (after the last step)
       update stable to the candidate image
       wait for ready, updated and observedGeneration
  -> Healthy
```

لا تبدأ `Pausing` مؤقت المكوث حتى تكون كل نسخ عملية نشر المرشَّح جاهزة لتلك
الخطوة. وأثناء بدء الحاويات تُدفع مهلة الخطوة إلى الأمام، فلا يستهلك سحب صورة
بطيء نافذة التحليل. والخطوة ذات `analysis: false` تتقدم بلا استعلام Prometheus.

تمنح `Analyzing` الخطوة `slo.analysisTimeout` لإنتاج عيّنة ناجحة حاسمة. أول عيّنة
ناجحة تقدّم الخطوة وتصفّر `consecutiveFailures`. والعيّنة المخالفة تزيد العدّاد
وتضبط الشرط `SLOBreached`؛ والعيّنة الناجحة تزيله.

تكتشف `Promoting` ما إذا كانت عملية النشر المستقرة على صورة الإصدار أصلًا قبل أن
تقرر اكتمال الدحرجة. ولا تُكتب `Healthy` إلا عندما يكون
`readyReplicas >= spec.replicas` و`updatedReplicas >= spec.replicas` و
`status.observedGeneration >= metadata.generation`. الحاويات القديمة التي ما
تزال جاهزة لا تستوفي الفحص.

### Blue/green

```
startRelease
  -> CuttingOver
       create green at full replica count
       wait for every green pod
       set Service/sample selector track=green
  -> Analyzing
       sample Prometheus for track=green
  -> Promoting
       update stable to the green image
       wait for every stable pod
       set Service/sample selector track=stable
       delete green
  -> Healthy
```

فشل blue/green يعيد محدِّد الخدمة إلى `stable` قبل حذف عملية نشر green.

### أوزان حركة المرور

تُقسَّم حركة canary بعدد النسخ خلف خدمة واحدة. لمجموع `N` ووزن `W` بين 1 و99،
يحصل المرشَّح على `ceil(N * W / 100)`، محصورًا في نسخة واحدة على الأقل و`N - 1`
على الأكثر؛ ويحصل المسار المستقر على الباقي. مع `N = 1` يحصل المرشَّح على صفر
نسخ، فلا ينشئ إصدار canary على نسخة واحدة مرشَّحًا. وعند `W = 100` يحصل المرشَّح
على كل النسخ.

القسمة نسبة من نقاط النهاية الجاهزة، لا موجّه على مستوى الطلب. لا تعرف الخدمة
النسب المئوية؛ يوزّع kube-proxy على الحاويات التي يطابقها المحدِّد.

## محفّز التراجع

ثلاثة أحداث تستدعي `failRelease`:

1. `consecutiveFailures >= slo.failureLimit`. العيّنة الناجحة تصفّر العدّاد، فالحد
   يعد المخالفات المتتالية.
2. انتهاء مهلة التحليل دون عيّنة ناجحة حاسمة. ويشمل ذلك حالة عدم إجابة
   Prometheus أصلًا.
3. انتهاء ميزانية الإصدار كله. `rolloutBudget` مجموع مكوث كل خطوة، و
   `failureLimit * analysisInterval` لكل خطوة محلَّلة، و`analysisTimeout` واحدة،
   زائد خمس دقائق لبدء الحاويات والدحرجة المستقرة.

خطأ استعلام Prometheus ليس مخالفة ولا نجاحًا. يسجّل المتحكّم الخطأ، ويصدر حدث
`AnalysisError`، ويعيد الطلب إلى الطابور. يبقى الإصدار موقوفًا حتى تنجح عيّنة أو
تنتهي مهلة التحليل، فتُستدعى `failRelease` حينها. الاستعلام الفاشل يستطيع تأخير
دحرجة؛ ولا يستطيع ترقيتها.

تنفّذ `failRelease` الخطوات نفسها لكل محفّز:

1. في blue/green، إعادة محدِّد الخدمة إلى `stable`.
2. ضمان تشغيل عملية النشر المستقرة لـ `status.stableImage` بعدد النسخ كاملًا.
3. حذف عمليات نشر canary وgreen.
4. مسح الإصدار الجاري وصورة الهدف.
5. ضبط `status.lastFailedImage` و`status.lastFailureReason`، وزيادة
   `status.rollbackCount`، وإضافة مدخل `rolledBack` في مقدمة `status.history`.
6. ضبط الطور `Degraded` والشروط
   `Progressing=False/Reason=RolledBack` و`SLOBreached=True` و
   `RolledBack=True/AutomaticRollback`، و`Available` من عدد الحاويات المستقرة
   الجاهزة.

عندما تكون `spec.rollbackOnFailure` مساوية `false`، تضبط المخالفة `Degraded`
وتترك المرشَّح في مكانه. هذا وضع يدوي مقصود، وليس الافتراضي.

## بوابات SLO

كل عيّنة ثلاث استعلامات PromQL مقابل مسار المرشَّح:

| البوابة | التعبير الافتراضي | القرار |
|---|---|---|
| معدّل الأخطاء | `sum(rate(gravity_http_requests_total{namespace, gravity_app, track, code=~"5.."}[window])) / clamp_min(sum(rate(...[window])), 0.000001)` | كسر، يجب أن يكون `<= errorRateThreshold` |
| زمن الاستجابة p99 | `histogram_quantile(0.99, sum(rate(gravity_http_request_duration_seconds_bucket{...}[window])) by (le)) * 1000` | مللي ثانية، يجب أن يكون `<= latencyP99ThresholdMs` |
| حجم الطلبات | `sum(increase(gravity_http_requests_total{...}[window]))` | يجب أن يكون `>= minRequests` |

تُوسَّع القوالب بـ `{{.Namespace}}` و`{{.App}}` و`{{.Track}}` و`{{.Window}}`.
الاستعلام الذي لا يعيد أي سلسلة يُقرأ صفرًا. والاستعلام الذي يعيد أكثر من سلسلة
واحدة خطأ، لأن Gravity يتوقع تجميعًا واحدًا.

يستبدل `spec.slo.queries` أي قالب من القوالب الثلاثة لكل تطبيق. ويُخزَّن عميل
Prometheus مؤقتًا حسب نقطة النهاية ومجموعة الاستعلامات، بمهلة افتراضية عشر ثوان
تضبطها `-prometheus-timeout`.

## أنماط الفشل والحالة

| الطور | المعنى |
|---|---|
| `Initializing` | عملية النشر المستقرة الأولى موجودة وليست جاهزة بالكامل |
| `Progressing` | إصدار جارٍ، أو عملية النشر المستقرة تتوسع |
| `Healthy` | كل نسخة مضبوطة جاهزة على الصورة المستقرة |
| `Degraded` | تُراجع إصدار، أو تُحتجز صورة فاشلة |
| `Failed` | المواصفة غير صالحة |

الشروط (Conditions) هي `Available` و`Progressing` و`SLOBreached` و`RolledBack`.
وكل شرط يحمل `observedGeneration`. وتغطي الأحداث `ReleaseStarted` و
`DeploymentCreated` و`DeploymentUpdated` و`StepAdvanced` و`ReleaseSuperseded` و
`SLOBreach` و`AnalysisError` و`RolledBack` و`ReleasePromoted`.

يُعالَج الحذف بمُنهٍ نهائي يحذف عمليات النشر والخدمات التي يديرها Gravity قبل
إزالة `GravityApp`.

## التزامن

يستخدم المدير العامل المفرد الافتراضي في controller-runtime لمتحكّم
`GravityApp`. و`-leader-elect` متاح ويستخدم عقد الإجارة `gravity.sifr.dev`.
وRBAC والمراقبة على مستوى العنقود كله.

## ذات صلة

- [Verification](verification.md)
- [Limits](limits.md)

</div>
