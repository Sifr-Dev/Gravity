# A rollout that cannot pass a gate it failed

Gravity is a Kubernetes operator for stateless web applications. You declare a `GravityApp` with an image, a replica count, traffic steps and SLO limits. The operator creates the Deployments and Services, moves the canary forward, reads error rate and p99 latency from Prometheus before each promotion, and returns to the last image that passed when a gate fails.

The project is 4,377 lines of Go including its tests, with 26 test functions, and almost all of its design effort went into one question: what stops a release from being reported healthy when it is not.

## The guarantee, and how the loop enforces it

Four properties hold in `internal/controller/gravityapp_controller.go`, and each one closes a way a rollout controller usually lies.

**A gate passes on evidence.** At every canary step with `analysis: true`, and at the blue/green gate, the operator queries Prometheus for the candidate track and requires error rate at or below the threshold, p99 at or below the latency threshold, and at least `minRequests` requests in the window. A sample below `minRequests` is inconclusive. It is neither a pass nor a breach, and the step keeps sampling until the analysis deadline.

**An observability failure is not a pass.** If Prometheus errors, times out, or returns more than one aggregate series, the release stays parked. When the deadline expires without a conclusive passing sample, the operator rolls back. There is no code path from a failed query to a promotion. This is the failure mode I have seen most often in other rollout tools: a missing series reads as zero, zero errors looks like health, and the canary ships.

**Promotion is observed, not assumed.** After the last step the stable Deployment is updated to the new image, and `Healthy` is written only when `readyReplicas` and `updatedReplicas` both meet the replica count and the Deployment's `observedGeneration` matches its generation. Until then the phase stays `Progressing`, even while the old pods are still serving traffic.

**Rollback is durable.** `failureLimit` consecutive breaching samples, an analysis timeout or an expired rollout budget all call the same path: delete the canary or green Deployment, scale stable back to the last good image, restore the blue/green Service selector, and write the failed image to `status.lastFailedImage`. The same spec will not retry that image. A new image or a spec change starts a new release.

The gate itself is a small pure function, `slo.Evaluate`, which returns a `Decision` with three fields: whether the sample was evaluable, whether it passed, and a message that is copied verbatim into `status.lastAnalysis`. Making it pure means the decision logic is tested without a cluster, and the status field tells an operator exactly which threshold failed.

## What it actually did on a cluster

`evidence/` holds captured terminal output from a kind cluster, `kindest/node:v1.37.0`, one node, one operator replica, the bundled single-replica Prometheus. The demo promotes `sample-app:2.0.0`, then rolls out `sample-app:3.0.0`, which is built with a 90% 5xx rate and 700 ms of added latency, and Gravity rolls it back to `2.0.0`. The captured output includes the `kubectl` state, the events, the operator log and the Prometheus queries behind each decision.

That demo is the claim I am willing to make: on one cluster, with a workload that fails its gates, the operator refused the release and restored the previous image. It is not a claim about a fleet.

## The limits that matter

**Traffic weights are replica splits, not request routing.** The candidate gets `ceil(replicas * weight / 100)`, at least one replica and at most `replicas - 1`. There is no proxy, no service mesh, no Gateway API integration and no header or cookie affinity. With four replicas you cannot express 10%. With one replica there is no canary at all.

**The final canary step is not gated by default.** The default steps are 25%, 50% and 100%, and the 100% step has `analysis: false`, so a bad image can serve all traffic during that last shift before the stable Deployment is updated. Setting `analysis: true` on the last step closes it. I left the default as it is and documented the hole, which is a choice a reader can disagree with.

**Prometheus is required and it is the only backend.** One aggregate value per query. No Thanos, no Cortex, no remote read, no multi-cluster query. A workload that is not scraped never passes a gate, so it rolls back at the deadline instead of promoting. That is the correct failure direction and it is still a failure.

**One cluster, one namespace per app.** Cluster-wide watch and RBAC, no fleet controller. Leader election exists as a flag but every recorded run used one operator replica, so multi-replica operation is untested.

## What I took from building it

The dangerous part of a rollout controller is not the happy path. It is the empty result. A metrics query that returns nothing, a Deployment that has not yet reported its new generation, a Service selector left pointing at a deleted track: each of these looks like success to a controller that only checks for errors.

So I wrote the failure states down first, as a list of conditions under which the operator is not allowed to say `Healthy`, and then wrote the reconcile loop so each condition maps to a branch. The status field carries the reason, which means a person debugging a stuck release reads the same sentence the operator used to decide.

A second lesson: a gate is only as good as its unit tests. `slo.Evaluate` is pure, so the boundary cases, exactly at threshold, one request below `minRequests`, an error rate that breaches on the third sample, are all tested without a cluster. The cluster evidence proves the wiring. The unit tests prove the arithmetic.

---

# نشرة لا تعبر بوابة فشلت فيها

Gravity مشغّل Kubernetes لتطبيقات ويب بلا حالة. تعلن `GravityApp` فيها الصورة وعدد النسخ وخطوات المرور وحدود مستوى الخدمة. وينشئ المشغّل النشرات والخدمات، ويحرّك الكناري إلى الأمام، ويقرأ نسبة الخطأ وزمن الاستجابة المئين 99 من Prometheus قبل كل ترقية، ويعود إلى آخر صورة نجحت حين تفشل بوابة.

المشروع 4377 سطر Go مع اختباراته و26 دالة اختبار، وذهب معظم جهد التصميم إلى سؤال واحد: ما الذي يمنع الإبلاغ عن نشرة سليمة وهي ليست كذلك.

## الضمان وكيف تفرضه الحلقة

تصحّ أربع خصائص في `internal/controller/gravityapp_controller.go`، وكل واحدة تسدّ طريقًا تكذب فيه عادةً مشغّلات النشر.

**البوابة تعبر بدليل.** عند كل خطوة كناري فيها `analysis: true`، وعند بوابة الأزرق/الأخضر، يستعلم المشغّل Prometheus عن مسار المرشح ويشترط نسبة خطأ عند الحد أو دونه، وزمن مئين 99 عند الحد أو دونه، وطلبات لا تقل عن `minRequests` في النافذة. والعينة تحت `minRequests` غير حاسمة: لا نجاح ولا إخلال، وتستمر الخطوة في أخذ العينات حتى نهاية المهلة.

**فشل الرصد ليس نجاحًا.** إن أعاد Prometheus خطأً أو انتهت مهلته أو أعاد أكثر من سلسلة مجمّعة واحدة، بقيت النشرة متوقفة. وعند انتهاء المهلة دون عينة ناجحة حاسمة يعود المشغّل. ولا يوجد مسار في الكود من استعلام فاشل إلى ترقية. وهذا أكثر أنماط الفشل التي رأيتها في أدوات النشر الأخرى: سلسلة مفقودة تُقرأ صفرًا، وصفر أخطاء يبدو صحة، والكناري يمضي.

**الترقية تُلاحظ ولا تُفترض.** بعد الخطوة الأخيرة تُحدّث النشرة المستقرة إلى الصورة الجديدة، ولا تُكتب `Healthy` إلا إذا بلغ `readyReplicas` و`updatedReplicas` عدد النسخ، وطابق `observedGeneration` الجيل. وحتى ذلك الحين تبقى المرحلة `Progressing`، ولو كانت الحاويات القديمة تخدم.

**العودة متينة.** عدد `failureLimit` من العينات المخالفة المتتالية، أو مهلة تحليل، أو ميزانية نشر منتهية، كلها تستدعي المسار نفسه: حذف نشرة الكناري أو الأخضر، وإعادة المستقرة إلى آخر صورة سليمة، واستعادة محدّد خدمة الأزرق/الأخضر، وكتابة الصورة الفاشلة في `status.lastFailedImage`. والمواصفة نفسها لا تعيد المحاولة بتلك الصورة. وصورة جديدة أو تعديل في المواصفة يبدأ نشرة جديدة.

والبوابة نفسها دالة نقية صغيرة، `slo.Evaluate`، تعيد `Decision` بثلاثة حقول: هل كانت العينة قابلة للتقييم، وهل نجحت، ورسالة تُنسخ حرفيًا إلى `status.lastAnalysis`. وكونها نقية يعني اختبار منطق القرار دون عنقود، وحقل الحالة يقول للمشغّل أي حد فشل بالضبط.

## ما فعله فعليًا على عنقود

يحفظ `evidence/` مخرجات طرفية ملتقطة من عنقود kind، `kindest/node:v1.37.0`، عقدة واحدة، ونسخة مشغّل واحدة، وPrometheus المرفق بنسخة واحدة. والعرض يرقّي `sample-app:2.0.0`، ثم ينشر `sample-app:3.0.0` المبنية بنسبة 5xx تسعين بالمئة و700 مللي زمنًا مضافًا، فيعيده Gravity إلى `2.0.0`. وتشمل المخرجات حالة `kubectl` والأحداث وسجل المشغّل واستعلامات Prometheus خلف كل قرار.

هذا هو الادعاء الذي أقبله: على عنقود واحد، وبحمل يفشل في بواباته، رفض المشغّل النشرة وأعاد الصورة السابقة. وليس ادعاءً عن أسطول.

## الحدود المهمة

**أوزان المرور تقسيم نسخ لا توجيه طلبات.** يأخذ المرشح `ceil(replicas * weight / 100)`، بنسخة واحدة على الأقل و`replicas - 1` على الأكثر. لا وكيل ولا شبكة خدمات ولا تكامل Gateway API ولا ارتباط ترويسة أو كوكي. وبأربع نسخ لا يمكن التعبير عن 10%. وبنسخة واحدة لا كناري أصلًا.

**الخطوة الأخيرة غير محكومة ببوابة افتراضيًا.** الخطوات الافتراضية 25% و50% و100%، وخطوة 100% فيها `analysis: false`، فقد تخدم صورة سيئة كل المرور في ذلك الانتقال الأخير قبل تحديث النشرة المستقرة. ووضع `analysis: true` على الخطوة الأخيرة يسدّ ذلك. تركت الافتراضي كما هو ووثّقت الثغرة، وهذا خيار يمكن للقارئ أن يخالفني فيه.

**Prometheus مطلوب وهو الخلفية الوحيدة.** قيمة مجمّعة واحدة لكل استعلام. لا Thanos ولا Cortex ولا قراءة عن بعد ولا استعلام متعدد العناقيد. والحمل غير المُجمّع لا يعبر بوابة أبدًا، فيعود عند المهلة بدل أن يرقّى. وهذا اتجاه الفشل الصحيح، وهو فشل مع ذلك.

**عنقود واحد ومساحة اسم واحدة لكل تطبيق.** مراقبة وصلاحيات على مستوى العنقود، دون مشغّل أسطول. وانتخاب القائد موجود كعلم، لكن كل تشغيل مسجّل استخدم نسخة مشغّل واحدة، فالتشغيل بعدة نسخ غير مختبر.

## ما أخذته من بنائه

الجزء الخطير في مشغّل النشر ليس المسار السعيد، بل النتيجة الفارغة. استعلام مقاييس يعيد لا شيء، ونشرة لم تعلن جيلها الجديد بعد، ومحدّد خدمة بقي على مسار محذوف: كلها تبدو نجاحًا لمشغّل لا يفحص إلا الأخطاء.

لذلك كتبت حالات الفشل أولًا، كقائمة شروط لا يُسمح للمشغّل عندها بأن يقول `Healthy`، ثم كتبت حلقة المطابقة بحيث يقابل كل شرط فرعًا. ويحمل حقل الحالة السبب، فيقرأ من يفحص نشرة عالقة الجملة نفسها التي استخدمها المشغّل في قراره.

والدرس الثاني أن البوابة بقدر اختباراتها. فـ`slo.Evaluate` نقية، فتُختبر الحالات الحدية، عند الحد بالضبط، وطلب واحد تحت `minRequests`، ونسبة خطأ تخالف في العينة الثالثة، دون عنقود. وأدلة العنقود تثبت التوصيل، والاختبارات تثبت الحساب.
