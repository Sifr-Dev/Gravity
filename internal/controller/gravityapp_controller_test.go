package controller

import (
	"context"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	gravityv1 "github.com/Sifr-Dev/Gravity/api/v1alpha1"
	"github.com/Sifr-Dev/Gravity/internal/metrics"
)

const (
	testNS  = "default"
	testApp = "sample"
	imageV1 = "registry.example/gravity/sample-app:1.0.0"
	imageV2 = "registry.example/gravity/sample-app:2.0.0"
	imageV3 = "registry.example/gravity/sample-app:3.0.0"
)

type harness struct {
	t          *testing.T
	client     client.Client
	reconciler *GravityAppReconciler
	recorder   *record.FakeRecorder
	now        time.Time

	samples     []metrics.Result
	sampleErr   error
	sampleCalls int
	lastQuery   metrics.Query
}

func (h *harness) Source(string, gravityv1.QueryTemplates) metrics.Source { return h }

func (h *harness) Sample(_ context.Context, q metrics.Query) (metrics.Result, error) {
	h.sampleCalls++
	h.lastQuery = q
	if h.sampleErr != nil {
		return metrics.Result{}, h.sampleErr
	}
	if len(h.samples) == 0 {
		return metrics.Result{ErrorRate: 0.001, LatencyP99Ms: 120, Requests: 500}, nil
	}
	idx := h.sampleCalls - 1
	if idx >= len(h.samples) {
		idx = len(h.samples) - 1
	}
	return h.samples[idx], nil
}

func newHarness(t *testing.T, objects ...client.Object) *harness {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		t.Fatalf("add clientgo scheme: %v", err)
	}
	if err := gravityv1.AddToScheme(scheme); err != nil {
		t.Fatalf("add gravity scheme: %v", err)
	}

	c := fake.NewClientBuilder().
		WithScheme(scheme).
		WithStatusSubresource(&gravityv1.GravityApp{}, &appsv1.Deployment{}).
		WithObjects(objects...).
		Build()

	h := &harness{
		t:        t,
		client:   c,
		recorder: record.NewFakeRecorder(100),
		now:      time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC),
	}
	h.reconciler = NewGravityAppReconciler(c, scheme, h.recorder, h)
	h.reconciler.Clock = func() time.Time { return h.now }
	return h
}

func newApp(image string) *gravityv1.GravityApp {
	return &gravityv1.GravityApp{
		ObjectMeta: metav1.ObjectMeta{
			Name:       testApp,
			Namespace:  testNS,
			Generation: 1,
			Finalizers: []string{FinalizerName},
		},
		Spec: gravityv1.GravityAppSpec{
			Image:       image,
			Replicas:    4,
			Port:        8080,
			ServicePort: 80,
			Strategy:    gravityv1.StrategyCanary,
			Canary: gravityv1.CanarySpec{Steps: []gravityv1.CanaryStep{
				{Weight: 25, Pause: metav1.Duration{Duration: 2 * time.Second}, Analysis: true},
				{Weight: 50, Pause: metav1.Duration{Duration: 2 * time.Second}, Analysis: true},
				{Weight: 100, Pause: metav1.Duration{Duration: 2 * time.Second}, Analysis: false},
			}},
			SLO: gravityv1.SLOSpec{
				Endpoint:              "http://prometheus.test:9090",
				Window:                metav1.Duration{Duration: 30 * time.Second},
				MinRequests:           20,
				FailureLimit:          2,
				ErrorRateThreshold:    0.05,
				LatencyP99ThresholdMs: 500,
				AnalysisInterval:      metav1.Duration{Duration: 5 * time.Second},
				AnalysisTimeout:       metav1.Duration{Duration: 2 * time.Minute},
			},
			HistoryLimit: 10,
		},
	}
}

func (h *harness) reconcile() ctrl.Result {
	h.t.Helper()
	res, err := h.reconciler.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: types.NamespacedName{Namespace: testNS, Name: testApp},
	})
	if err != nil {
		h.t.Fatalf("Reconcile: %v", err)
	}
	return res
}

func (h *harness) app() *gravityv1.GravityApp {
	h.t.Helper()
	var a gravityv1.GravityApp
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: testApp}, &a); err != nil {
		h.t.Fatalf("get app: %v", err)
	}
	return &a
}

func (h *harness) updateApp(mutate func(*gravityv1.GravityApp)) {
	h.t.Helper()
	a := h.app()
	mutate(a)
	a.Generation++
	if err := h.client.Update(context.Background(), a); err != nil {
		h.t.Fatalf("update app: %v", err)
	}
}

func (h *harness) deployment(name string) *appsv1.Deployment {
	h.t.Helper()
	var d appsv1.Deployment
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: name}, &d); err != nil {
		h.t.Fatalf("get deployment %s: %v", name, err)
	}
	return &d
}

func (h *harness) hasDeployment(name string) bool {
	var d appsv1.Deployment
	err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: name}, &d)
	return err == nil
}

func (h *harness) markReady(name string, ready, updated int32) {
	h.t.Helper()
	var d appsv1.Deployment
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: name}, &d); err != nil {
		h.t.Fatalf("get deployment %s: %v", name, err)
	}
	d.Status.ReadyReplicas = ready
	d.Status.UpdatedReplicas = updated
	d.Status.Replicas = ready
	d.Status.AvailableReplicas = ready
	d.Status.ObservedGeneration = d.Generation
	if err := h.client.Status().Update(context.Background(), &d); err != nil {
		h.t.Fatalf("update deployment %s status: %v", name, err)
	}
}

func (h *harness) advance(d time.Duration) { h.now = h.now.Add(d) }

func (h *harness) events() []string {
	var out []string
	for {
		select {
		case e := <-h.recorder.Events:
			out = append(out, e)
		default:
			return out
		}
	}
}

func imageOf(d *appsv1.Deployment) string {
	if len(d.Spec.Template.Spec.Containers) == 0 {
		return ""
	}
	return d.Spec.Template.Spec.Containers[0].Image
}

func replicasOf(d *appsv1.Deployment) int32 {
	if d.Spec.Replicas == nil {
		return -1
	}
	return *d.Spec.Replicas
}

func conditionStatus(app *gravityv1.GravityApp, condType string) string {
	for _, c := range app.Status.Conditions {
		if c.Type == condType {
			return string(c.Status)
		}
	}
	return ""
}

func mustContain(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Fatalf("%q does not contain %q", got, want)
	}
}

// newHealthy returns a harness whose app has completed its first rollout.
func newHealthy(t *testing.T, app *gravityv1.GravityApp) *harness {
	t.Helper()
	h := newHarness(t, app)

	h.reconcile() // creates the stable Deployment
	if got := h.app().Status.Phase; got != gravityv1.PhaseInitializing {
		t.Fatalf("phase after first reconcile = %s, want Initializing", got)
	}
	h.markReady(testApp+"-stable", app.Spec.Replicas, app.Spec.Replicas)
	h.reconcile()
	if got := h.app().Status.Phase; got != gravityv1.PhaseHealthy {
		t.Fatalf("phase after readiness = %s, want Healthy (message %q)", got, h.app().Status.Message)
	}
	return h
}

func TestInitialDeploymentCreatesWorkloads(t *testing.T) {
	h := newHarness(t, newApp(imageV1))

	h.reconcile()

	app := h.app()
	if app.Status.StableImage != imageV1 {
		t.Fatalf("stableImage = %q, want %q", app.Status.StableImage, imageV1)
	}
	if app.Status.ObservedGeneration != app.Generation {
		t.Fatalf("observedGeneration = %d, want %d", app.Status.ObservedGeneration, app.Generation)
	}
	if app.Status.Phase == gravityv1.PhaseHealthy {
		t.Fatal("phase must not be Healthy before pods are ready")
	}
	if got := conditionStatus(app, gravityv1.ConditionAvailable); got != "False" {
		t.Fatalf("Available = %q, want False", got)
	}

	dep := h.deployment(testApp + "-stable")
	if imageOf(dep) != imageV1 {
		t.Fatalf("stable image = %q", imageOf(dep))
	}
	if replicasOf(dep) != app.Spec.Replicas {
		t.Fatalf("stable replicas = %d", replicasOf(dep))
	}
	if dep.Spec.Selector.MatchLabels[TrackLabel] != gravityv1.TrackStable {
		t.Fatalf("stable selector track = %q", dep.Spec.Selector.MatchLabels[TrackLabel])
	}

	var svc corev1.Service
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: testApp}, &svc); err != nil {
		t.Fatalf("service not created: %v", err)
	}
	if svc.Spec.Selector[AppLabel] != testApp {
		t.Fatalf("service selector = %v", svc.Spec.Selector)
	}

	h.markReady(testApp+"-stable", 4, 4)
	h.reconcile()
	app = h.app()
	if app.Status.Phase != gravityv1.PhaseHealthy {
		t.Fatalf("phase = %s, want Healthy (message %q)", app.Status.Phase, app.Status.Message)
	}
	if got := conditionStatus(app, gravityv1.ConditionAvailable); got != "True" {
		t.Fatalf("Available = %q, want True", got)
	}
	if app.Status.StableReplicas != 4 {
		t.Fatalf("stableReplicas = %d, want 4", app.Status.StableReplicas)
	}
}

func TestInvalidSpecIsReported(t *testing.T) {
	app := newApp(imageV1)
	app.Spec.Image = ""
	// Bypass the schema: an empty image cannot arrive through the API, but
	// the controller must still fail closed if it does.
	h := newHarness(t, app)

	h.reconcile()

	got := h.app()
	if got.Status.Phase != gravityv1.PhaseFailed {
		t.Fatalf("phase = %s, want Failed", got.Status.Phase)
	}
	mustContain(t, got.Status.Message, "spec.image")
	if h.hasDeployment(testApp + "-stable") {
		t.Fatal("no workload should be created for an invalid spec")
	}
}

func TestCanaryPromotion(t *testing.T) {
	h := newHealthy(t, newApp(imageV1))

	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = imageV2 })
	h.reconcile()

	app := h.app()
	if app.Status.Phase != gravityv1.PhaseProgressing {
		t.Fatalf("phase = %s, want Progressing", app.Status.Phase)
	}
	if app.Status.TargetImage != imageV2 {
		t.Fatalf("targetImage = %q", app.Status.TargetImage)
	}
	if app.Status.CandidateWeight != 25 {
		t.Fatalf("candidateWeight = %d, want 25", app.Status.CandidateWeight)
	}
	if app.Status.Release == nil || app.Status.Release.Phase != gravityv1.ReleasePausing {
		t.Fatalf("release = %+v", app.Status.Release)
	}

	canary := h.deployment(testApp + "-canary")
	if imageOf(canary) != imageV2 {
		t.Fatalf("canary image = %q", imageOf(canary))
	}
	if replicasOf(canary) != 1 { // ceil(4 * 25%)
		t.Fatalf("canary replicas = %d, want 1", replicasOf(canary))
	}
	if replicasOf(h.deployment(testApp+"-stable")) != 3 {
		t.Fatalf("stable replicas = %d, want 3", replicasOf(h.deployment(testApp+"-stable")))
	}

	// Step 1 -> 2.
	h.markReady(testApp+"-canary", 1, 1)
	h.advance(3 * time.Second)
	h.reconcile()
	app = h.app()
	if app.Status.CandidateWeight != 50 {
		t.Fatalf("candidateWeight = %d, want 50 (message %q)", app.Status.CandidateWeight, app.Status.Message)
	}
	if app.Status.LastAnalysis == nil || !app.Status.LastAnalysis.Passed {
		t.Fatalf("lastAnalysis = %+v, want a passing sample", app.Status.LastAnalysis)
	}
	if got := h.lastQuery.Track; got != gravityv1.TrackCanary {
		t.Fatalf("sampled track = %q, want canary", got)
	}
	if replicasOf(h.deployment(testApp+"-canary")) != 2 {
		t.Fatalf("canary replicas = %d, want 2", replicasOf(h.deployment(testApp+"-canary")))
	}

	// Step 2 -> 3.
	h.markReady(testApp+"-canary", 2, 2)
	h.advance(3 * time.Second)
	h.reconcile()
	if got := h.app().Status.CandidateWeight; got != 100 {
		t.Fatalf("candidateWeight = %d, want 100", got)
	}

	// Step 3 has no analysis gate; after its pause the release promotes.
	h.markReady(testApp+"-canary", 4, 4)
	h.advance(3 * time.Second)
	h.reconcile()
	app = h.app()
	if app.Status.Release == nil || app.Status.Release.Phase != gravityv1.ReleasePromoting {
		t.Fatalf("release = %+v, want Promoting", app.Status.Release)
	}
	if got := imageOf(h.deployment(testApp + "-stable")); got != imageV2 {
		t.Fatalf("stable image = %q, want %q", got, imageV2)
	}
	if app.Status.Phase == gravityv1.PhaseHealthy {
		t.Fatal("promotion must not be reported Healthy before the stable rollout completes")
	}

	// Complete the stable rollout.
	h.markReady(testApp+"-stable", 4, 4)
	h.reconcile()

	app = h.app()
	if app.Status.Phase != gravityv1.PhaseHealthy {
		t.Fatalf("phase = %s, want Healthy (message %q)", app.Status.Phase, app.Status.Message)
	}
	if app.Status.StableImage != imageV2 {
		t.Fatalf("stableImage = %q, want %q", app.Status.StableImage, imageV2)
	}
	if app.Status.Release != nil {
		t.Fatalf("release still set: %+v", app.Status.Release)
	}
	if h.hasDeployment(testApp + "-canary") {
		t.Fatal("canary deployment should be removed after promotion")
	}
	if len(app.Status.History) == 0 || app.Status.History[0].Outcome != "promoted" {
		t.Fatalf("history = %+v, want a promoted entry", app.Status.History)
	}
	if app.Status.RollbackCount != 0 {
		t.Fatalf("rollbackCount = %d, want 0", app.Status.RollbackCount)
	}
}

func TestCanaryRollbackOnSLOBreach(t *testing.T) {
	h := newHealthy(t, newApp(imageV1))
	h.samples = []metrics.Result{{ErrorRate: 0.92, LatencyP99Ms: 910, Requests: 300}}

	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = imageV2 })
	h.reconcile()
	h.markReady(testApp+"-canary", 1, 1)
	h.advance(3 * time.Second)

	// First breaching sample is not enough: failureLimit is 2.
	h.reconcile()
	app := h.app()
	if app.Status.Phase != gravityv1.PhaseProgressing {
		t.Fatalf("phase after first breach = %s, want Progressing", app.Status.Phase)
	}
	if app.Status.Release == nil || app.Status.Release.ConsecutiveFailures != 1 {
		t.Fatalf("release = %+v, want 1 consecutive failure", app.Status.Release)
	}
	if got := conditionStatus(app, gravityv1.ConditionSLOBreached); got != "True" {
		t.Fatalf("SLOBreached = %q, want True", got)
	}

	// Second breaching sample triggers rollback.
	h.advance(6 * time.Second)
	h.reconcile()
	app = h.app()

	if app.Status.Phase != gravityv1.PhaseDegraded {
		t.Fatalf("phase = %s, want Degraded (message %q)", app.Status.Phase, app.Status.Message)
	}
	if app.Status.StableImage != imageV1 {
		t.Fatalf("stableImage = %q, want the previous version %q", app.Status.StableImage, imageV1)
	}
	if app.Status.RollbackCount != 1 {
		t.Fatalf("rollbackCount = %d, want 1", app.Status.RollbackCount)
	}
	if app.Status.Release != nil {
		t.Fatalf("release should be cleared after rollback: %+v", app.Status.Release)
	}
	if app.Status.LastFailedImage != imageV2 {
		t.Fatalf("lastFailedImage = %q, want %q", app.Status.LastFailedImage, imageV2)
	}
	if h.hasDeployment(testApp + "-canary") {
		t.Fatal("canary deployment should be removed after rollback")
	}
	if got := replicasOf(h.deployment(testApp + "-stable")); got != 4 {
		t.Fatalf("stable replicas = %d, want 4", got)
	}
	if got := conditionStatus(app, gravityv1.ConditionRolledBack); got != "True" {
		t.Fatalf("RolledBack = %q, want True", got)
	}
	if got := conditionStatus(app, gravityv1.ConditionSLOBreached); got != "True" {
		t.Fatalf("SLOBreached = %q, want True", got)
	}
	mustContain(t, app.Status.LastFailureReason, "error rate")
	if len(app.Status.History) == 0 || app.Status.History[0].Outcome != "rolledBack" {
		t.Fatalf("history = %+v, want a rolledBack entry", app.Status.History)
	}

	eventList := strings.Join(h.events(), "\n")
	mustContain(t, eventList, "RolledBack")

	// The failing image must not be retried automatically.
	h.reconcile()
	app = h.app()
	if app.Status.Phase != gravityv1.PhaseDegraded {
		t.Fatalf("phase = %s, want the app to stay Degraded", app.Status.Phase)
	}
	if h.hasDeployment(testApp + "-canary") {
		t.Fatal("controller restarted a release for an image that already failed")
	}
	if app.Status.RollbackCount != 1 {
		t.Fatalf("rollbackCount = %d, want 1 (no repeated rollback)", app.Status.RollbackCount)
	}

	// A new image is allowed to proceed.
	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = "registry.example/gravity/sample-app:3.0.0" })
	h.reconcile()
	app = h.app()
	if app.Status.Phase != gravityv1.PhaseProgressing {
		t.Fatalf("phase = %s, want Progressing after a new image", app.Status.Phase)
	}
	if app.Status.Release == nil || app.Status.Release.Image != "registry.example/gravity/sample-app:3.0.0" {
		t.Fatalf("release = %+v", app.Status.Release)
	}
}

func TestInsufficientTrafficTimesOutAndRollsBack(t *testing.T) {
	h := newHealthy(t, newApp(imageV1))
	h.samples = []metrics.Result{{ErrorRate: 0, LatencyP99Ms: 20, Requests: 2}}

	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = imageV2 })
	h.reconcile()
	h.markReady(testApp+"-canary", 1, 1)
	h.advance(3 * time.Second)
	h.reconcile()

	app := h.app()
	if app.Status.Phase != gravityv1.PhaseProgressing {
		t.Fatalf("phase = %s, want Progressing", app.Status.Phase)
	}
	if app.Status.LastAnalysis == nil || app.Status.LastAnalysis.Passed {
		t.Fatalf("lastAnalysis = %+v", app.Status.LastAnalysis)
	}
	mustContain(t, app.Status.LastAnalysis.Message, "insufficient traffic")
	if app.Status.Release == nil || app.Status.Release.ConsecutiveFailures != 0 {
		t.Fatalf("inconclusive samples must not count as breaches: %+v", app.Status.Release)
	}

	// Analysis deadline is 2m; after it the release fails closed.
	h.advance(3 * time.Minute)
	h.reconcile()

	app = h.app()
	if app.Status.Phase != gravityv1.PhaseDegraded {
		t.Fatalf("phase = %s, want Degraded (message %q)", app.Status.Phase, app.Status.Message)
	}
	mustContain(t, app.Status.LastFailureReason, "timed out")
}

func TestMetricsOutageDoesNotPromote(t *testing.T) {
	h := newHealthy(t, newApp(imageV1))
	h.sampleErr = context.DeadlineExceeded

	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = imageV2 })
	h.reconcile()
	h.markReady(testApp+"-canary", 1, 1)
	h.advance(3 * time.Second)
	h.reconcile()

	app := h.app()
	if app.Status.Phase != gravityv1.PhaseProgressing {
		t.Fatalf("phase = %s, want Progressing", app.Status.Phase)
	}
	if app.Status.LastAnalysis != nil {
		t.Fatalf("lastAnalysis = %+v, want nil after a metrics error", app.Status.LastAnalysis)
	}
	if h.hasDeployment(testApp+"-canary") == false {
		t.Fatal("canary should be kept while metrics are unavailable")
	}
	eventList := strings.Join(h.events(), "\n")
	mustContain(t, eventList, "AnalysisError")
}

func TestBlueGreenCutoverAndPromotion(t *testing.T) {
	app := newApp(imageV1)
	app.Spec.Strategy = gravityv1.StrategyBlueGreen
	h := newHealthy(t, app)

	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = imageV2 })
	h.reconcile()

	green := h.deployment(testApp + "-green")
	if imageOf(green) != imageV2 || replicasOf(green) != 4 {
		t.Fatalf("green deployment = image %q replicas %d", imageOf(green), replicasOf(green))
	}
	if got := h.app().Status.CandidateWeight; got != 0 {
		t.Fatalf("candidateWeight before cutover = %d, want 0", got)
	}
	var svc corev1.Service
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: testApp}, &svc); err != nil {
		t.Fatal(err)
	}
	if track := svc.Spec.Selector[TrackLabel]; track != "" {
		t.Fatalf("service selector changed before green was ready: %q", track)
	}

	h.markReady(testApp+"-green", 4, 4)
	h.reconcile()

	app2 := h.app()
	if got := app2.Status.CandidateWeight; got != 100 {
		t.Fatalf("candidateWeight after cutover = %d, want 100", got)
	}
	if got := h.lastQuery.Track; got != gravityv1.TrackGreen {
		t.Fatalf("sampled track = %q, want green", got)
	}
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: testApp}, &svc); err != nil {
		t.Fatal(err)
	}
	if track := svc.Spec.Selector[TrackLabel]; track != gravityv1.TrackGreen {
		t.Fatalf("service selector = %q, want green during analysis", track)
	}

	// Promotion updates the stable workload and waits for it.
	h.markReady(testApp+"-stable", 4, 4)
	h.reconcile()
	if h.hasDeployment(testApp + "-green") {
		t.Fatal("green deployment should be removed after promotion")
	}
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: testApp}, &svc); err != nil {
		t.Fatal(err)
	}
	if track := svc.Spec.Selector[TrackLabel]; track != gravityv1.TrackStable {
		t.Fatalf("service selector = %q, want stable after promotion", track)
	}
	if got := h.app().Status.StableImage; got != imageV2 {
		t.Fatalf("stableImage = %q, want %q", got, imageV2)
	}
}

func TestBlueGreenRollbackRestoresStableTraffic(t *testing.T) {
	app := newApp(imageV1)
	app.Spec.Strategy = gravityv1.StrategyBlueGreen
	h := newHealthy(t, app)
	h.samples = []metrics.Result{{ErrorRate: 0.75, LatencyP99Ms: 100, Requests: 400}}

	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = imageV2 })
	h.reconcile()
	h.markReady(testApp+"-green", 4, 4)
	h.reconcile() // cutover, first breach
	h.advance(6 * time.Second)
	h.reconcile() // second breach -> rollback

	got := h.app()
	if got.Status.Phase != gravityv1.PhaseDegraded {
		t.Fatalf("phase = %s, want Degraded", got.Status.Phase)
	}
	var svc corev1.Service
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: testApp}, &svc); err != nil {
		t.Fatal(err)
	}
	if track := svc.Spec.Selector[TrackLabel]; track != gravityv1.TrackStable {
		t.Fatalf("service selector = %q, want stable after rollback", track)
	}
	if h.hasDeployment(testApp + "-green") {
		t.Fatal("green deployment should be removed after rollback")
	}
}

func TestDeletionRemovesWorkloads(t *testing.T) {
	h := newHealthy(t, newApp(imageV1))
	h.markReady(testApp+"-stable", 4, 4)
	h.reconcile()

	a := h.app()
	if err := h.client.Delete(context.Background(), a); err != nil {
		t.Fatalf("delete app: %v", err)
	}
	h.reconcile()

	if h.hasDeployment(testApp + "-stable") {
		t.Fatal("stable deployment was not deleted")
	}
	var svc corev1.Service
	err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: testApp}, &svc)
	if !apierrors.IsNotFound(err) {
		t.Fatalf("service still exists (err=%v)", err)
	}
	var gone gravityv1.GravityApp
	err = h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: testApp}, &gone)
	if !apierrors.IsNotFound(err) {
		t.Fatalf("GravityApp still exists after finalizer removal (err=%v)", err)
	}
}

func TestUnreadyCandidateRollsBackAtRolloutDeadline(t *testing.T) {
	h := newHealthy(t, newApp(imageV1))

	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = imageV2 })
	h.reconcile()

	// The canary pods never become ready; the whole-release budget expires.
	h.advance(20 * time.Minute)
	h.reconcile()

	app := h.app()
	if app.Status.Phase != gravityv1.PhaseDegraded {
		t.Fatalf("phase = %s, want Degraded (message %q)", app.Status.Phase, app.Status.Message)
	}
	mustContain(t, app.Status.LastFailureReason, "rollout budget")
	if h.hasDeployment(testApp + "-canary") {
		t.Fatal("unready canary should be removed")
	}
	if app.Status.RollbackCount != 1 {
		t.Fatalf("rollbackCount = %d, want 1", app.Status.RollbackCount)
	}
}

func TestCanaryRollbackDisabledHoldsDegraded(t *testing.T) {
	h := newHealthy(t, newApp(imageV1))
	h.samples = []metrics.Result{{ErrorRate: 0.9, LatencyP99Ms: 50, Requests: 300}}

	h.updateApp(func(a *gravityv1.GravityApp) {
		a.Spec.Image = imageV2
		rollback := false
		a.Spec.RollbackOnFailure = &rollback
	})
	h.reconcile()
	h.markReady(testApp+"-canary", 1, 1)
	h.advance(3 * time.Second)
	h.reconcile() // breach 1
	h.advance(6 * time.Second)
	h.reconcile() // breach 2, rollback disabled

	app := h.app()
	if app.Status.Phase != gravityv1.PhaseDegraded {
		t.Fatalf("phase = %s, want Degraded (message %q)", app.Status.Phase, app.Status.Message)
	}
	if app.Status.RollbackCount != 0 {
		t.Fatalf("rollbackCount = %d, want 0 while rollback is disabled", app.Status.RollbackCount)
	}
	if app.Status.Release == nil || app.Status.Release.ConsecutiveFailures < 2 {
		t.Fatalf("breaching release should be held in status, got %+v", app.Status.Release)
	}
	if !h.hasDeployment(testApp + "-canary") {
		t.Fatal("canary must stay in place when rollback is disabled")
	}
	if imageOf(h.deployment(testApp+"-stable")) != imageV1 {
		t.Fatalf("stable image changed without a promotion")
	}
	if got := conditionStatus(app, gravityv1.ConditionSLOBreached); got != "True" {
		t.Fatalf("SLOBreached = %q, want True", got)
	}

	// Re-enabling rollback lets the same breach revert the release.
	h.updateApp(func(a *gravityv1.GravityApp) {
		rollback := true
		a.Spec.RollbackOnFailure = &rollback
	})
	h.reconcile()
	app = h.app()
	if app.Status.RollbackCount != 1 {
		t.Fatalf("rollbackCount = %d, want 1 after enabling rollback", app.Status.RollbackCount)
	}
	if app.Status.Phase != gravityv1.PhaseDegraded {
		t.Fatalf("phase = %s, want Degraded", app.Status.Phase)
	}
	if h.hasDeployment(testApp + "-canary") {
		t.Fatal("canary should be removed after the deferred rollback")
	}
}

func TestSupersededReleaseStartsFromTheNewSpec(t *testing.T) {
	h := newHealthy(t, newApp(imageV1))

	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = imageV2 })
	h.reconcile() // canary v2 at 25%

	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = imageV3 })
	h.reconcile()

	app := h.app()
	if app.Status.Release == nil || app.Status.Release.Image != imageV3 {
		t.Fatalf("release = %+v, want the newest image", app.Status.Release)
	}
	if got := imageOf(h.deployment(testApp + "-canary")); got != imageV3 {
		t.Fatalf("canary image = %q, want %q", got, imageV3)
	}
	if app.Status.StableImage != imageV1 {
		t.Fatalf("stableImage = %q, want %q", app.Status.StableImage, imageV1)
	}
	if len(app.Status.History) != 1 || app.Status.History[0].Outcome != "superseded" || app.Status.History[0].Image != imageV2 {
		t.Fatalf("history = %+v, want the abandoned v2 release", app.Status.History)
	}
}

func TestHistoryLimitTrimsSupersededReleases(t *testing.T) {
	app := newApp(imageV1)
	app.Spec.HistoryLimit = 2
	h := newHealthy(t, app)

	for _, image := range []string{imageV2, "registry.example/gravity/sample-app:3.0.0", "registry.example/gravity/sample-app:4.0.0"} {
		h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = image })
		h.reconcile()
	}
	got := h.app()
	if len(got.Status.History) != 2 {
		t.Fatalf("history entries = %d, want 2: %+v", len(got.Status.History), got.Status.History)
	}
	for _, record := range got.Status.History {
		if record.Outcome != "superseded" {
			t.Fatalf("unexpected history outcome: %+v", record)
		}
	}
}

func TestBlueGreenRolloutBudgetRollsBack(t *testing.T) {
	app := newApp(imageV1)
	app.Spec.Strategy = gravityv1.StrategyBlueGreen
	h := newHealthy(t, app)

	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = imageV2 })
	h.reconcile()
	if !h.hasDeployment(testApp + "-green") {
		t.Fatal("green deployment was not created")
	}

	// The green pods never become ready; the release budget expires.
	h.advance(20 * time.Minute)
	h.reconcile()

	got := h.app()
	if got.Status.Phase != gravityv1.PhaseDegraded {
		t.Fatalf("phase = %s, want Degraded (message %q)", got.Status.Phase, got.Status.Message)
	}
	mustContain(t, got.Status.LastFailureReason, "rollout budget")
	if h.hasDeployment(testApp + "-green") {
		t.Fatal("green deployment should be removed after the rollback")
	}
	if got.Status.RollbackCount != 1 {
		t.Fatalf("rollbackCount = %d, want 1", got.Status.RollbackCount)
	}
	var svc corev1.Service
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: testApp}, &svc); err != nil {
		t.Fatal(err)
	}
	if track := svc.Spec.Selector[TrackLabel]; track != gravityv1.TrackStable {
		t.Fatalf("service selector = %q, want stable after rollback", track)
	}
}

func TestDeletionDuringReleaseCleansUpBothTracks(t *testing.T) {
	h := newHealthy(t, newApp(imageV1))
	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = imageV2 })
	h.reconcile()
	if !h.hasDeployment(testApp + "-canary") {
		t.Fatal("canary deployment was not created")
	}

	if err := h.client.Delete(context.Background(), h.app()); err != nil {
		t.Fatalf("delete app: %v", err)
	}
	h.reconcile()

	for _, name := range []string{testApp + "-stable", testApp + "-canary"} {
		if h.hasDeployment(name) {
			t.Fatalf("deployment %s still exists after cleanup", name)
		}
	}
	var svc corev1.Service
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: testApp + "-canary"}, &svc); !apierrors.IsNotFound(err) {
		t.Fatalf("canary service still exists (err=%v)", err)
	}
}

func TestDefaultsAreAppliedWithoutMutatingSpec(t *testing.T) {
	app := newApp(imageV1)
	app.Finalizers = nil
	app.Spec.Replicas = 0
	app.Spec.Port = 0
	app.Spec.ServicePort = 0
	app.Spec.Strategy = ""
	app.Spec.Canary.Steps = nil
	app.Spec.SLO = gravityv1.SLOSpec{}
	app.Spec.HistoryLimit = 0
	app.Spec.RollbackOnFailure = nil

	h := newHarness(t, app)
	h.reconcile() // adds the finalizer
	h.reconcile() // creates the workload

	got := h.app()
	if got.Spec.Replicas != 0 || got.Spec.Port != 0 {
		t.Fatalf("controller mutated the stored spec: replicas=%d port=%d", got.Spec.Replicas, got.Spec.Port)
	}
	dep := h.deployment(testApp + "-stable")
	if replicasOf(dep) != 2 {
		t.Fatalf("default replicas = %d, want 2", replicasOf(dep))
	}
	if got := dep.Spec.Template.Spec.Containers[0].Ports[0].ContainerPort; got != 8080 {
		t.Fatalf("default container port = %d, want 8080", got)
	}
	var svc corev1.Service
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: testApp}, &svc); err != nil {
		t.Fatal(err)
	}
	if svc.Spec.Ports[0].Port != 80 {
		t.Fatalf("default service port = %d, want 80", svc.Spec.Ports[0].Port)
	}

	h.markReady(testApp+"-stable", 2, 2)
	h.reconcile()
	if got := h.app(); got.Status.Phase != gravityv1.PhaseHealthy {
		t.Fatalf("phase = %s, want Healthy", got.Status.Phase)
	}

	// The default three-step canary applies to the next image.
	h.updateApp(func(a *gravityv1.GravityApp) { a.Spec.Image = imageV3 })
	h.reconcile()
	if got := h.app(); got.Status.Release == nil || got.Status.Release.TotalSteps != 3 {
		t.Fatalf("release = %+v, want the three default steps", got.Status.Release)
	}
	if got := replicasOf(h.deployment(testApp + "-canary")); got != 1 {
		t.Fatalf("canary replicas = %d, want 1 of 2 at 25%%", got)
	}
}

func TestDeploymentDriftIsConverged(t *testing.T) {
	h := newHealthy(t, newApp(imageV1))

	// Drift the managed fields: image, env, resources and scrape annotations.
	var dep appsv1.Deployment
	if err := h.client.Get(context.Background(), types.NamespacedName{Namespace: testNS, Name: testApp + "-stable"}, &dep); err != nil {
		t.Fatal(err)
	}
	dep.Spec.Template.Spec.Containers[0].Image = "rogue:latest"
	dep.Spec.Template.Spec.Containers[0].Env = nil
	dep.Spec.Template.Spec.Containers[0].Resources = corev1.ResourceRequirements{}
	dep.Spec.Template.Annotations = nil
	dep.Labels = nil
	if err := h.client.Update(context.Background(), &dep); err != nil {
		t.Fatal(err)
	}

	h.updateApp(func(a *gravityv1.GravityApp) {
		a.Spec.Env = []corev1.EnvVar{{Name: "EXTRA", Value: "1"}}
		a.Spec.PodAnnotations = map[string]string{"example.com/injected": "true"}
	})
	h.reconcile()

	got := h.deployment(testApp + "-stable")
	container := got.Spec.Template.Spec.Containers[0]
	if container.Image != imageV1 {
		t.Fatalf("image = %q, want %q", container.Image, imageV1)
	}
	env := map[string]string{}
	for _, kv := range container.Env {
		env[kv.Name] = kv.Value
	}
	if env["GRAVITY_TRACK"] != gravityv1.TrackStable || env["EXTRA"] != "1" {
		t.Fatalf("env = %v, want the operator env plus the spec override", env)
	}
	if got.Spec.Template.Annotations["prometheus.io/scrape"] != "true" ||
		got.Spec.Template.Annotations["example.com/injected"] != "true" {
		t.Fatalf("annotations = %v", got.Spec.Template.Annotations)
	}
	if got.Labels[AppLabel] != testApp || got.Labels[ManagedLabel] != "true" {
		t.Fatalf("labels = %v", got.Labels)
	}
}

func TestSplitReplicas(t *testing.T) {
	for _, total := range []int32{1, 2, 3, 4, 7} {
		for _, weight := range []int32{0, 1, 25, 50, 99, 100} {
			stable, candidate := splitReplicas(total, weight)
			if stable+candidate != total {
				t.Fatalf("total=%d weight=%d: stable+candidate=%d", total, weight, stable+candidate)
			}
			if candidate < 0 || stable < 0 {
				t.Fatalf("total=%d weight=%d: negative split (%d,%d)", total, weight, stable, candidate)
			}
			switch weight {
			case 0:
				if candidate != 0 {
					t.Fatalf("total=%d weight=0: candidate=%d", total, candidate)
				}
			case 100:
				if stable != 0 {
					t.Fatalf("total=%d weight=100: stable=%d", total, stable)
				}
			default:
				if total == 1 {
					// A single replica always stays on the stable track so
					// the Service never loses its only endpoint.
					if candidate != 0 {
						t.Fatalf("total=1 weight=%d: candidate=%d, want 0", weight, candidate)
					}
					continue
				}
				if candidate < 1 || candidate > total-1 {
					t.Fatalf("total=%d weight=%d: candidate=%d out of range", total, weight, candidate)
				}
			}
		}
	}
}
