// Package controller reconciles GravityApp resources.
package controller

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/record"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/log"

	gravityv1 "github.com/Sifr-Dev/Gravity/api/v1alpha1"
	"github.com/Sifr-Dev/Gravity/internal/metrics"
	"github.com/Sifr-Dev/Gravity/internal/slo"
)

// Labels applied to every workload Gravity creates.
const (
	FinalizerName = "gravity.sifr.dev/finalizer"

	NameLabel      = "app.kubernetes.io/name"
	ManagedByLabel = "app.kubernetes.io/managed-by"
	ManagedByValue = "gravity"
	AppLabel       = "gravity.sifr.dev/app"
	TrackLabel     = "gravity.sifr.dev/track"
	ManagedLabel   = "gravity.sifr.dev/managed"

	// RevisionHistoryLimit keeps a small number of old ReplicaSets so a
	// rollback is immediate.
	RevisionHistoryLimit = int32(3)

	readyRequeue  = 2 * time.Second
	steadyRequeue = 5 * time.Second
)

// GravityAppReconciler reconciles GravityApp objects into Deployments and
// Services and gates releases on Prometheus SLO samples.
type GravityAppReconciler struct {
	client.Client
	Scheme   *runtime.Scheme
	Recorder record.EventRecorder
	Metrics  metrics.Provider
	Clock    func() time.Time
}

// NewGravityAppReconciler builds a reconciler with sane defaults.
func NewGravityAppReconciler(c client.Client, scheme *runtime.Scheme, recorder record.EventRecorder, src metrics.Provider) *GravityAppReconciler {
	return &GravityAppReconciler{
		Client:   c,
		Scheme:   scheme,
		Recorder: recorder,
		Metrics:  src,
		Clock:    time.Now,
	}
}

func (r *GravityAppReconciler) now() time.Time {
	if r.Clock == nil {
		return time.Now()
	}
	return r.Clock()
}

// SetupWithManager registers the controller.
func (r *GravityAppReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&gravityv1.GravityApp{}).
		Owns(&appsv1.Deployment{}).
		Owns(&corev1.Service{}).
		Complete(r)
}

// Reconcile drives one GravityApp towards its desired state.
func (r *GravityAppReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	var app gravityv1.GravityApp
	if err := r.Get(ctx, req.NamespacedName, &app); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}

	if !app.DeletionTimestamp.IsZero() {
		if controllerutil.ContainsFinalizer(&app, FinalizerName) {
			if err := r.cleanup(ctx, &app); err != nil {
				return ctrl.Result{}, err
			}
			controllerutil.RemoveFinalizer(&app, FinalizerName)
			if err := r.Update(ctx, &app); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	if !controllerutil.ContainsFinalizer(&app, FinalizerName) {
		controllerutil.AddFinalizer(&app, FinalizerName)
		if err := r.Update(ctx, &app); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	before := app.DeepCopy()
	result, err := r.reconcile(ctx, &app)
	if !reflect.DeepEqual(before.Status, app.Status) {
		if patchErr := r.patchStatus(ctx, &app, before); patchErr != nil {
			if err != nil {
				logger.Error(patchErr, "failed to persist status after reconcile error")
			} else {
				err = patchErr
			}
		}
	}
	return result, err
}

func (r *GravityAppReconciler) reconcile(ctx context.Context, app *gravityv1.GravityApp) (ctrl.Result, error) {
	spec := app.Spec.Effective()
	now := r.now()

	if err := spec.Validate(); err != nil {
		r.setPhase(app, gravityv1.PhaseFailed, "invalid spec: "+err.Error())
		r.setCondition(app, gravityv1.ConditionAvailable, metav1.ConditionFalse, "InvalidSpec", err.Error())
		r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionFalse, "InvalidSpec", err.Error())
		return ctrl.Result{}, nil
	}

	app.Status.ObservedGeneration = app.Generation
	app.Status.TotalReplicas = spec.Replicas

	if err := r.ensureServices(ctx, app, spec); err != nil {
		return ctrl.Result{}, err
	}

	if app.Status.StableImage == "" {
		return r.reconcileInitial(ctx, app, spec, now)
	}

	if app.Status.Release != nil {
		return r.reconcileRelease(ctx, app, spec, now)
	}

	if app.Status.StableImage != spec.Image {
		// Do not retry an image that already failed its gates; a new image
		// (or an explicit clear of status.lastFailedImage) starts a new
		// release.
		if app.Status.LastFailedImage != "" && app.Status.LastFailedImage == spec.Image {
			r.setPhase(app, gravityv1.PhaseDegraded, fmt.Sprintf(
				"holding image %s: the previous release was rolled back (%s)",
				spec.Image, app.Status.LastFailureReason))
			return ctrl.Result{}, nil
		}
		return r.startRelease(ctx, app, spec, now)
	}

	return r.reconcileSteady(ctx, app, spec, now)
}

// reconcileInitial deploys the first version without a canary.
func (r *GravityAppReconciler) reconcileInitial(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, now time.Time) (ctrl.Result, error) {
	dep, err := r.ensureDeployment(ctx, app, spec, stableName(app), spec.Image, gravityv1.TrackStable, spec.Replicas)
	if err != nil {
		return ctrl.Result{}, err
	}
	ready, _, err := r.deploymentState(ctx, app.Namespace, dep.Name)
	if err != nil {
		return ctrl.Result{}, err
	}

	app.Status.StableImage = spec.Image
	app.Status.CandidateReplicas = 0
	app.Status.CandidateWeight = 0
	app.Status.StableReplicas = ready

	if ready >= spec.Replicas {
		r.setPhase(app, gravityv1.PhaseHealthy, fmt.Sprintf("stable %s serving traffic with %d/%d ready replicas", spec.Image, ready, spec.Replicas))
		r.setCondition(app, gravityv1.ConditionAvailable, metav1.ConditionTrue, "MinimumReplicasAvailable", "all stable replicas are ready")
		r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionFalse, "RolloutComplete", "initial deployment is ready")
		return ctrl.Result{}, nil
	}

	r.setPhase(app, gravityv1.PhaseInitializing, fmt.Sprintf("waiting for stable %s: %d/%d replicas ready", spec.Image, ready, spec.Replicas))
	r.setCondition(app, gravityv1.ConditionAvailable, metav1.ConditionFalse, "MinimumReplicasUnavailable", "stable pods are not ready yet")
	r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionTrue, "Deploying", "creating the initial stable workload")
	return ctrl.Result{RequeueAfter: readyRequeue}, nil
}

// reconcileSteady keeps the stable workload converged once a version is
// promoted.
func (r *GravityAppReconciler) reconcileSteady(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, now time.Time) (ctrl.Result, error) {
	dep, err := r.ensureDeployment(ctx, app, spec, stableName(app), spec.Image, gravityv1.TrackStable, spec.Replicas)
	if err != nil {
		return ctrl.Result{}, err
	}
	// Leftovers from a completed release must not keep running.
	for _, name := range []string{canaryName(app), greenName(app)} {
		if err := r.deleteDeployment(ctx, app, name); err != nil {
			return ctrl.Result{}, err
		}
	}
	ready, _, err := r.deploymentState(ctx, app.Namespace, dep.Name)
	if err != nil {
		return ctrl.Result{}, err
	}
	app.Status.StableReplicas = ready
	app.Status.CandidateReplicas = 0
	app.Status.CandidateWeight = 0
	app.Status.Release = nil

	if ready >= spec.Replicas {
		r.setPhase(app, gravityv1.PhaseHealthy, fmt.Sprintf("stable %s serving traffic with %d/%d ready replicas", spec.Image, ready, spec.Replicas))
		r.setCondition(app, gravityv1.ConditionAvailable, metav1.ConditionTrue, "MinimumReplicasAvailable", "all stable replicas are ready")
		r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionFalse, "RolloutComplete", "no release in progress")
		return ctrl.Result{}, nil
	}

	r.setPhase(app, gravityv1.PhaseProgressing, fmt.Sprintf("stable %s scaled to %d, %d ready", spec.Image, spec.Replicas, ready))
	r.setCondition(app, gravityv1.ConditionAvailable, metav1.ConditionFalse, "MinimumReplicasUnavailable", "stable pods are not ready yet")
	r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionTrue, "Scaling", "waiting for stable replicas")
	return ctrl.Result{RequeueAfter: steadyRequeue}, nil
}

// startRelease creates the candidate workload and the release record.
func (r *GravityAppReconciler) startRelease(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, now time.Time) (ctrl.Result, error) {
	rel := &gravityv1.ReleaseStatus{
		ID:              newReleaseID(),
		Image:           spec.Image,
		Strategy:        spec.Strategy,
		StepIndex:       0,
		TotalSteps:      int32(len(spec.Canary.Steps)),
		Phase:           gravityv1.ReleasePausing,
		StartedAt:       metav1.NewTime(now),
		UpdatedAt:       metav1.NewTime(now),
		RolloutDeadline: timePtr(now.Add(rolloutBudget(spec))),
	}
	if spec.Strategy == gravityv1.StrategyBlueGreen {
		rel.Phase = gravityv1.ReleaseCuttingOver
	}
	app.Status.Release = rel
	app.Status.TargetImage = spec.Image
	app.Status.LastAnalysis = nil
	app.Status.CandidateWeight = 0

	if spec.Strategy == gravityv1.StrategyCanary {
		step := spec.Canary.Steps[0]
		stableReplicas, candidateReplicas := splitReplicas(spec.Replicas, step.Weight)
		pause := step.Pause.Duration
		if pause < time.Second {
			pause = time.Second
		}
		rel.StepDeadline = timePtr(now.Add(pause))
		app.Status.CandidateWeight = step.Weight
		r.event(app, corev1.EventTypeNormal, "ReleaseStarted", fmt.Sprintf(
			"rolling out %s with canary strategy (step 1/%d, weight %d%%)", spec.Image, len(spec.Canary.Steps), step.Weight))
		message := fmt.Sprintf("release %s started: canary step 1/%d at %d%%", spec.Image, len(spec.Canary.Steps), step.Weight)
		r.setPhase(app, gravityv1.PhaseProgressing, message)
		r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionTrue, "Releasing", message)
		r.setCondition(app, gravityv1.ConditionSLOBreached, metav1.ConditionFalse, "NoBreach", "release is within its SLO gates")
		r.setCondition(app, gravityv1.ConditionRolledBack, metav1.ConditionFalse, "NoRollback", "no rollback during this release")
		if err := r.applyCanaryStep(ctx, app, spec, step, stableReplicas, candidateReplicas); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{RequeueAfter: readyRequeue}, nil
	}

	r.event(app, corev1.EventTypeNormal, "ReleaseStarted", fmt.Sprintf(
		"rolling out %s with blue/green strategy", spec.Image))
	message := fmt.Sprintf("release %s started: creating green workload", spec.Image)
	r.setPhase(app, gravityv1.PhaseProgressing, message)
	r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionTrue, "Releasing", message)
	r.setCondition(app, gravityv1.ConditionSLOBreached, metav1.ConditionFalse, "NoBreach", "release is within its SLO gates")
	r.setCondition(app, gravityv1.ConditionRolledBack, metav1.ConditionFalse, "NoRollback", "no rollback during this release")
	if _, err := r.ensureDeployment(ctx, app, spec, greenName(app), spec.Image, gravityv1.TrackGreen, spec.Replicas); err != nil {
		return ctrl.Result{}, err
	}
	return ctrl.Result{RequeueAfter: readyRequeue}, nil
}

func (r *GravityAppReconciler) reconcileRelease(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, now time.Time) (ctrl.Result, error) {
	rel := app.Status.Release

	if rel.Image != spec.Image || rel.Strategy != spec.Strategy {
		r.supersede(ctx, app, spec, rel, now)
		return r.startRelease(ctx, app, spec, now)
	}

	if spec.Strategy == gravityv1.StrategyBlueGreen {
		return r.reconcileBlueGreen(ctx, app, spec, now)
	}
	return r.reconcileCanary(ctx, app, spec, now)
}

// supersede abandons an in-flight release because the spec changed.
func (r *GravityAppReconciler) supersede(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, rel *gravityv1.ReleaseStatus, now time.Time) {
	r.recordHistory(app, rel.Image, rel.StartedAt, "superseded", fmt.Sprintf("spec changed to %s", spec.Image), now)
	r.event(app, corev1.EventTypeNormal, "ReleaseSuperseded", fmt.Sprintf(
		"release %s superseded by %s", rel.Image, spec.Image))
	_ = r.deleteDeployment(ctx, app, canaryName(app))
	_ = r.deleteDeployment(ctx, app, greenName(app))
	if rel.Strategy == gravityv1.StrategyBlueGreen {
		_ = r.setServiceTrack(ctx, app, gravityv1.TrackStable)
	}
	app.Status.Release = nil
	app.Status.CandidateWeight = 0
	app.Status.CandidateReplicas = 0
}

func (r *GravityAppReconciler) reconcileCanary(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, now time.Time) (ctrl.Result, error) {
	rel := app.Status.Release
	steps := spec.Canary.Steps

	if rel.RolloutDeadline != nil && !now.Before(rel.RolloutDeadline.Time) {
		return r.failRelease(ctx, app, spec, now, fmt.Sprintf(
			"release exceeded its %s rollout budget before all canary steps completed", rolloutBudget(spec)))
	}

	if int(rel.StepIndex) >= len(steps) {
		return r.promote(ctx, app, spec, now, "all canary steps passed their SLO gates")
	}

	step := steps[rel.StepIndex]
	stableReplicas, candidateReplicas := splitReplicas(spec.Replicas, step.Weight)
	if err := r.applyCanaryStep(ctx, app, spec, step, stableReplicas, candidateReplicas); err != nil {
		return ctrl.Result{}, err
	}
	app.Status.CandidateWeight = step.Weight
	app.Status.TargetImage = rel.Image

	stableReady, _, err := r.deploymentState(ctx, app.Namespace, stableName(app))
	if err != nil {
		return ctrl.Result{}, err
	}
	candidateReady, _, err := r.deploymentState(ctx, app.Namespace, canaryName(app))
	if err != nil {
		return ctrl.Result{}, err
	}
	app.Status.StableReplicas = stableReady
	app.Status.CandidateReplicas = candidateReady
	r.setCondition(app, gravityv1.ConditionAvailable, boolCond(stableReady+candidateReady > 0), "ReplicasAvailable",
		fmt.Sprintf("%d stable and %d canary replicas ready", stableReady, candidateReady))

	switch rel.Phase {
	case gravityv1.ReleasePausing:
		// The dwell timer only starts once the candidate pods for this step
		// are actually serving.
		if candidateReplicas > 0 && candidateReady < candidateReplicas {
			rel.StepDeadline = timePtr(now.Add(nonZero(step.Pause.Duration, time.Second)))
			rel.UpdatedAt = metav1.NewTime(now)
			msg := fmt.Sprintf("step %d/%d: waiting for canary pods (%d/%d ready)", rel.StepIndex+1, len(steps), candidateReady, candidateReplicas)
			r.setPhase(app, gravityv1.PhaseProgressing, msg)
			r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionTrue, "ScalingCanary", msg)
			return ctrl.Result{RequeueAfter: readyRequeue}, nil
		}
		if rel.StepDeadline != nil && now.Before(rel.StepDeadline.Time) {
			msg := fmt.Sprintf("step %d/%d: holding %d%% canary until %s", rel.StepIndex+1, len(steps), step.Weight, rel.StepDeadline.UTC().Format(time.RFC3339))
			r.setPhase(app, gravityv1.PhaseProgressing, msg)
			r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionTrue, "Pausing", msg)
			return ctrl.Result{RequeueAfter: untilDeadline(now, rel.StepDeadline)}, nil
		}
		if !step.Analysis {
			return r.advanceStep(ctx, app, spec, now, "step has no analysis gate")
		}
		rel.Phase = gravityv1.ReleaseAnalyzing
		rel.AnalysisDeadline = timePtr(now.Add(nonZero(spec.SLO.AnalysisTimeout.Duration, time.Minute)))
		rel.ConsecutiveFailures = 0
		rel.UpdatedAt = metav1.NewTime(now)
		msg := fmt.Sprintf("step %d/%d: analysing %d%% canary against SLOs", rel.StepIndex+1, len(steps), step.Weight)
		r.setPhase(app, gravityv1.PhaseProgressing, msg)
		r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionTrue, "Analyzing", msg)
		return r.sampleAndDecide(ctx, app, spec, now, gravityv1.TrackCanary)

	case gravityv1.ReleaseAnalyzing:
		return r.sampleAndDecide(ctx, app, spec, now, gravityv1.TrackCanary)

	default:
		// Unknown phase (for example after a controller upgrade): restart
		// the dwell period rather than skipping a gate.
		rel.Phase = gravityv1.ReleasePausing
		rel.StepDeadline = timePtr(now.Add(nonZero(step.Pause.Duration, time.Second)))
		return ctrl.Result{RequeueAfter: readyRequeue}, nil
	}
}

// sampleAndDecide queries the SLO backend and either advances, holds or
// rolls the release back.
func (r *GravityAppReconciler) sampleAndDecide(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, now time.Time, track string) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	rel := app.Status.Release
	interval := nonZero(spec.SLO.AnalysisInterval.Duration, 10*time.Second)

	if rel.AnalysisDeadline != nil && !now.Before(rel.AnalysisDeadline.Time) {
		reason := fmt.Sprintf("analysis timed out at step %d/%d without a conclusive SLO sample", rel.StepIndex+1, rel.TotalSteps)
		if app.Status.LastAnalysis != nil {
			reason += ": " + app.Status.LastAnalysis.Message
		}
		return r.failRelease(ctx, app, spec, now, reason)
	}

	source := r.Metrics.Source(spec.SLO.Endpoint, spec.SLO.Queries)
	sample, err := source.Sample(ctx, metrics.Query{
		Namespace: app.Namespace,
		App:       app.Name,
		Track:     track,
		Window:    spec.SLO.Window.Duration,
	})
	if err != nil {
		// A metrics outage is not proof of a healthy release. Keep the
		// release parked until the analysis deadline, then fail closed.
		logger.Error(err, "slo sample failed", "track", track)
		r.event(app, corev1.EventTypeWarning, "AnalysisError", "Prometheus query failed: "+err.Error())
		rel.UpdatedAt = metav1.NewTime(now)
		return ctrl.Result{RequeueAfter: interval}, nil
	}

	decision := slo.Evaluate(
		slo.Observation{ErrorRate: sample.ErrorRate, LatencyP99Ms: sample.LatencyP99Ms, Requests: sample.Requests},
		slo.Thresholds{ErrorRate: spec.SLO.ErrorRateThreshold, LatencyP99Ms: spec.SLO.LatencyP99ThresholdMs, MinRequests: spec.SLO.MinRequests},
	)
	app.Status.LastAnalysis = &gravityv1.AnalysisResult{
		Time:         metav1.NewTime(now),
		Track:        track,
		ErrorRate:    sample.ErrorRate,
		LatencyP99Ms: sample.LatencyP99Ms,
		Requests:     sample.Requests,
		Passed:       decision.Passed,
		Message:      decision.Message,
	}

	if !decision.Evaluable {
		rel.UpdatedAt = metav1.NewTime(now)
		r.setPhase(app, gravityv1.PhaseProgressing, decision.Message)
		r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionTrue, "AwaitingTraffic", decision.Message)
		return ctrl.Result{RequeueAfter: interval}, nil
	}

	if decision.Passed {
		rel.ConsecutiveFailures = 0
		rel.UpdatedAt = metav1.NewTime(now)
		r.setCondition(app, gravityv1.ConditionSLOBreached, metav1.ConditionFalse, "WithinSLO", decision.Message)
		return r.advanceStep(ctx, app, spec, now, decision.Message)
	}

	rel.ConsecutiveFailures++
	rel.UpdatedAt = metav1.NewTime(now)
	r.setCondition(app, gravityv1.ConditionSLOBreached, metav1.ConditionTrue, "AnalysisFailed", decision.Message)
	r.event(app, corev1.EventTypeWarning, "SLOBreach", fmt.Sprintf(
		"%s (breach %d/%d)", decision.Message, rel.ConsecutiveFailures, spec.SLO.FailureLimit))

	if rel.ConsecutiveFailures >= spec.SLO.FailureLimit {
		if !spec.RollbackEnabled() {
			msg := "SLO breached but automatic rollback is disabled: " + decision.Message
			r.setPhase(app, gravityv1.PhaseDegraded, msg)
			return ctrl.Result{RequeueAfter: interval}, nil
		}
		return r.failRelease(ctx, app, spec, now, decision.Message)
	}

	msg := fmt.Sprintf("SLO breach %d/%d at step %d/%d: %s",
		rel.ConsecutiveFailures, spec.SLO.FailureLimit, rel.StepIndex+1, rel.TotalSteps, decision.Message)
	r.setPhase(app, gravityv1.PhaseProgressing, msg)
	return ctrl.Result{RequeueAfter: interval}, nil
}

func (r *GravityAppReconciler) advanceStep(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, now time.Time, reason string) (ctrl.Result, error) {
	rel := app.Status.Release
	rel.StepIndex++
	rel.ConsecutiveFailures = 0
	rel.Phase = gravityv1.ReleasePausing
	rel.AnalysisDeadline = nil
	rel.UpdatedAt = metav1.NewTime(now)

	// Blue/green has a single analysis gate and no traffic steps.
	if spec.Strategy == gravityv1.StrategyBlueGreen {
		return r.promote(ctx, app, spec, now, reason)
	}

	if int(rel.StepIndex) >= len(spec.Canary.Steps) {
		return r.promote(ctx, app, spec, now, reason)
	}

	next := spec.Canary.Steps[rel.StepIndex]
	rel.StepDeadline = timePtr(now.Add(nonZero(next.Pause.Duration, time.Second)))
	stableReplicas, candidateReplicas := splitReplicas(spec.Replicas, next.Weight)
	if err := r.applyCanaryStep(ctx, app, spec, next, stableReplicas, candidateReplicas); err != nil {
		return ctrl.Result{}, err
	}
	app.Status.CandidateWeight = next.Weight
	msg := fmt.Sprintf("step %d/%d passed (%s); weight %d%%", rel.StepIndex, len(spec.Canary.Steps), reason, next.Weight)
	r.setPhase(app, gravityv1.PhaseProgressing, msg)
	r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionTrue, "Advancing", msg)
	r.event(app, corev1.EventTypeNormal, "StepAdvanced", msg)
	return ctrl.Result{RequeueAfter: untilDeadline(now, rel.StepDeadline)}, nil
}

// promote moves the stable workload to the candidate image and waits for it
// to become ready before reporting Healthy.
func (r *GravityAppReconciler) promote(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, now time.Time, reason string) (ctrl.Result, error) {
	rel := app.Status.Release

	// Detect whether this pass starts a new stable rollout. A Deployment's
	// ReadyReplicas still counts old pods, so the rollout must be observed
	// at least once before it can be reported as complete.
	needsRollout := true
	var current appsv1.Deployment
	switch err := r.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: stableName(app)}, &current); {
	case err == nil:
		needsRollout = len(current.Spec.Template.Spec.Containers) == 0 ||
			current.Spec.Template.Spec.Containers[0].Image != rel.Image
	case apierrors.IsNotFound(err):
		needsRollout = true
	default:
		return ctrl.Result{}, err
	}

	dep, err := r.ensureDeployment(ctx, app, spec, stableName(app), rel.Image, gravityv1.TrackStable, spec.Replicas)
	if err != nil {
		return ctrl.Result{}, err
	}
	ready, updated, err := r.deploymentState(ctx, app.Namespace, dep.Name)
	if err != nil {
		return ctrl.Result{}, err
	}

	if needsRollout || ready < spec.Replicas || updated < spec.Replicas || dep.Status.ObservedGeneration < dep.Generation {
		rel.Phase = gravityv1.ReleasePromoting
		rel.UpdatedAt = metav1.NewTime(now)
		app.Status.Release = rel
		app.Status.TargetImage = rel.Image
		app.Status.StableReplicas = ready
		msg := fmt.Sprintf("promoting %s: stable %d/%d ready, canary still serving", rel.Image, ready, spec.Replicas)
		r.setPhase(app, gravityv1.PhaseProgressing, msg)
		r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionTrue, "Promoting", msg)
		return ctrl.Result{RequeueAfter: readyRequeue}, nil
	}

	if spec.Strategy == gravityv1.StrategyBlueGreen {
		if err := r.setServiceTrack(ctx, app, gravityv1.TrackStable); err != nil {
			return ctrl.Result{}, err
		}
	}
	for _, name := range []string{canaryName(app), greenName(app)} {
		if err := r.deleteDeployment(ctx, app, name); err != nil {
			return ctrl.Result{}, err
		}
	}

	app.Status.StableImage = rel.Image
	app.Status.StableReplicas = ready
	app.Status.CandidateReplicas = 0
	app.Status.CandidateWeight = 0
	app.Status.Release = nil
	app.Status.TargetImage = ""
	app.Status.LastFailedImage = ""
	app.Status.LastFailureReason = ""
	r.recordHistory(app, rel.Image, rel.StartedAt, "promoted", reason, now)
	r.setPhase(app, gravityv1.PhaseHealthy, fmt.Sprintf("promoted %s: %s", rel.Image, reason))
	r.setCondition(app, gravityv1.ConditionAvailable, metav1.ConditionTrue, "MinimumReplicasAvailable", "all stable replicas are ready")
	r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionFalse, "RolloutComplete", reason)
	r.setCondition(app, gravityv1.ConditionRolledBack, metav1.ConditionFalse, "NoRollback", "release completed successfully")
	r.event(app, corev1.EventTypeNormal, "ReleasePromoted", fmt.Sprintf("promoted %s: %s", rel.Image, reason))
	return ctrl.Result{}, nil
}

// failRelease reverts traffic to the stable version and records why.
func (r *GravityAppReconciler) failRelease(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, now time.Time, reason string) (ctrl.Result, error) {
	rel := app.Status.Release
	if rel == nil {
		return ctrl.Result{}, nil
	}

	// Only blue/green ever changes the Service selector; a canary Service
	// intentionally selects both tracks.
	if spec.Strategy == gravityv1.StrategyBlueGreen {
		if err := r.setServiceTrack(ctx, app, gravityv1.TrackStable); err != nil {
			return ctrl.Result{}, err
		}
	}
	stableDep, err := r.ensureDeployment(ctx, app, spec, stableName(app), app.Status.StableImage, gravityv1.TrackStable, spec.Replicas)
	if err != nil {
		return ctrl.Result{}, err
	}
	for _, name := range []string{canaryName(app), greenName(app)} {
		if err := r.deleteDeployment(ctx, app, name); err != nil {
			return ctrl.Result{}, err
		}
	}
	ready, _, err := r.deploymentState(ctx, app.Namespace, stableDep.Name)
	if err != nil {
		return ctrl.Result{}, err
	}

	app.Status.StableReplicas = ready
	app.Status.CandidateReplicas = 0
	app.Status.CandidateWeight = 0
	app.Status.Release = nil
	app.Status.TargetImage = ""
	app.Status.LastFailedImage = rel.Image
	app.Status.LastFailureReason = reason
	app.Status.RollbackCount++
	r.recordHistory(app, rel.Image, rel.StartedAt, "rolledBack", reason, now)

	msg := fmt.Sprintf("rolled back %s to %s: %s", rel.Image, app.Status.StableImage, reason)
	r.setPhase(app, gravityv1.PhaseDegraded, msg)
	r.setCondition(app, gravityv1.ConditionAvailable, boolCond(ready > 0), "ReplicasAvailable",
		fmt.Sprintf("%d stable replicas ready after rollback", ready))
	r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionFalse, "RolledBack", msg)
	r.setCondition(app, gravityv1.ConditionSLOBreached, metav1.ConditionTrue, "AnalysisFailed", reason)
	r.setCondition(app, gravityv1.ConditionRolledBack, metav1.ConditionTrue, "AutomaticRollback", msg)
	r.event(app, corev1.EventTypeWarning, "RolledBack", msg)
	return ctrl.Result{}, nil
}

// reconcileBlueGreen shifts all traffic to the green workload, gates it on
// SLOs, then promotes it by updating the stable workload.
func (r *GravityAppReconciler) reconcileBlueGreen(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, now time.Time) (ctrl.Result, error) {
	rel := app.Status.Release
	if rel.RolloutDeadline != nil && !now.Before(rel.RolloutDeadline.Time) {
		return r.failRelease(ctx, app, spec, now, fmt.Sprintf(
			"green workload did not pass its gates within the %s rollout budget", rolloutBudget(spec)))
	}

	green, err := r.ensureDeployment(ctx, app, spec, greenName(app), rel.Image, gravityv1.TrackGreen, spec.Replicas)
	if err != nil {
		return ctrl.Result{}, err
	}
	ready, _, err := r.deploymentState(ctx, app.Namespace, green.Name)
	if err != nil {
		return ctrl.Result{}, err
	}
	app.Status.CandidateReplicas = ready
	if rel.Phase != gravityv1.ReleaseAnalyzing && rel.Phase != gravityv1.ReleasePromoting {
		app.Status.CandidateWeight = 0
	}

	switch rel.Phase {
	case gravityv1.ReleaseCuttingOver:
		if ready < spec.Replicas {
			msg := fmt.Sprintf("green workload %d/%d ready", ready, spec.Replicas)
			r.setPhase(app, gravityv1.PhaseProgressing, msg)
			r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionTrue, "WaitingForGreen", msg)
			return ctrl.Result{RequeueAfter: readyRequeue}, nil
		}
		if err := r.setServiceTrack(ctx, app, gravityv1.TrackGreen); err != nil {
			return ctrl.Result{}, err
		}
		rel.Phase = gravityv1.ReleaseAnalyzing
		rel.AnalysisDeadline = timePtr(now.Add(nonZero(spec.SLO.AnalysisTimeout.Duration, time.Minute)))
		rel.ConsecutiveFailures = 0
		rel.UpdatedAt = metav1.NewTime(now)
		app.Status.CandidateWeight = 100
		msg := "all traffic shifted to green; analysing before promotion"
		r.setPhase(app, gravityv1.PhaseProgressing, msg)
		r.setCondition(app, gravityv1.ConditionProgressing, metav1.ConditionTrue, "Analyzing", msg)
		r.event(app, corev1.EventTypeNormal, "TrafficShifted", "100% of service traffic now targets the green workload")
		return r.sampleAndDecide(ctx, app, spec, now, gravityv1.TrackGreen)

	case gravityv1.ReleaseAnalyzing:
		app.Status.CandidateWeight = 100
		return r.sampleAndDecide(ctx, app, spec, now, gravityv1.TrackGreen)

	case gravityv1.ReleasePromoting:
		return r.promote(ctx, app, spec, now, "blue/green release passed its SLO gates")

	default:
		rel.Phase = gravityv1.ReleaseCuttingOver
		return ctrl.Result{RequeueAfter: readyRequeue}, nil
	}
}

func (r *GravityAppReconciler) applyCanaryStep(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, step gravityv1.CanaryStep, stableReplicas, candidateReplicas int32) error {
	if _, err := r.ensureDeployment(ctx, app, spec, stableName(app), app.Status.StableImage, gravityv1.TrackStable, stableReplicas); err != nil {
		return err
	}
	_, err := r.ensureDeployment(ctx, app, spec, canaryName(app), app.Status.Release.Image, gravityv1.TrackCanary, candidateReplicas)
	return err
}

// --- workload helpers -------------------------------------------------

func stableName(app *gravityv1.GravityApp) string { return app.Name + "-stable" }
func canaryName(app *gravityv1.GravityApp) string { return app.Name + "-canary" }
func greenName(app *gravityv1.GravityApp) string  { return app.Name + "-green" }

func (r *GravityAppReconciler) ensureDeployment(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, name, image, track string, replicas int32) (*appsv1.Deployment, error) {
	desired := deploymentFor(app, spec, name, image, track, replicas)

	var result *appsv1.Deployment
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		var existing appsv1.Deployment
		err := r.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: name}, &existing)
		if apierrors.IsNotFound(err) {
			if err := controllerutil.SetControllerReference(app, desired, r.Scheme); err != nil {
				return fmt.Errorf("set owner on deployment %s: %w", name, err)
			}
			if err := r.Create(ctx, desired); err != nil {
				return fmt.Errorf("create deployment %s: %w", name, err)
			}
			r.event(app, corev1.EventTypeNormal, "DeploymentCreated", fmt.Sprintf("created deployment %s for %s", name, image))
			result = desired
			return nil
		}
		if err != nil {
			return err
		}
		if !metav1.IsControlledBy(&existing, app) {
			return fmt.Errorf("deployment %s already exists and is not controlled by GravityApp %s", name, app.Name)
		}

		changed := false
		if existing.Spec.Replicas == nil || *existing.Spec.Replicas != replicas {
			existing.Spec.Replicas = int32Ptr(replicas)
			changed = true
		}
		if len(existing.Spec.Template.Spec.Containers) == 0 {
			existing.Spec.Template.Spec.Containers = desired.Spec.Template.Spec.Containers
			changed = true
		} else if mergeContainer(&existing.Spec.Template.Spec.Containers[0], &desired.Spec.Template.Spec.Containers[0]) {
			changed = true
		}
		// Keep labels and the scrape annotations converged.
		if !reflect.DeepEqual(existing.Labels, desired.Labels) {
			existing.Labels = desired.Labels
			changed = true
		}
		if !reflect.DeepEqual(existing.Spec.Template.Labels, desired.Spec.Template.Labels) {
			existing.Spec.Template.Labels = desired.Spec.Template.Labels
			changed = true
		}
		if !reflect.DeepEqual(existing.Spec.Template.Annotations, desired.Spec.Template.Annotations) {
			existing.Spec.Template.Annotations = desired.Spec.Template.Annotations
			changed = true
		}
		if changed {
			if err := r.Update(ctx, &existing); err != nil {
				return fmt.Errorf("update deployment %s: %w", name, err)
			}
			r.event(app, corev1.EventTypeNormal, "DeploymentUpdated", fmt.Sprintf("converged deployment %s", name))
		}
		result = &existing
		return nil
	})
	return result, err
}

// mergeContainer converges the fields Gravity owns onto an existing container.
// It leaves fields added by the API server or a mutating webhook (extra
// sidecars, defaulted probe timings) untouched instead of replacing the whole
// pod template on every reconcile.
func mergeContainer(existing, desired *corev1.Container) bool {
	changed := false
	if existing.Name != desired.Name {
		existing.Name = desired.Name
		changed = true
	}
	if existing.Image != desired.Image {
		existing.Image = desired.Image
		changed = true
	}
	if existing.ImagePullPolicy != desired.ImagePullPolicy {
		existing.ImagePullPolicy = desired.ImagePullPolicy
		changed = true
	}
	if !reflect.DeepEqual(existing.Ports, desired.Ports) {
		existing.Ports = desired.Ports
		changed = true
	}
	if !reflect.DeepEqual(existing.Env, desired.Env) {
		existing.Env = desired.Env
		changed = true
	}
	if !reflect.DeepEqual(existing.Resources, desired.Resources) {
		existing.Resources = desired.Resources
		changed = true
	}
	if !probeHandlerEqual(existing.ReadinessProbe, desired.ReadinessProbe) {
		existing.ReadinessProbe = desired.ReadinessProbe
		changed = true
	}
	if !probeHandlerEqual(existing.LivenessProbe, desired.LivenessProbe) {
		existing.LivenessProbe = desired.LivenessProbe
		changed = true
	}
	return changed
}

func probeHandlerEqual(existing, desired *corev1.Probe) bool {
	if existing == nil || desired == nil {
		return existing == nil && desired == nil
	}
	return reflect.DeepEqual(existing.HTTPGet, desired.HTTPGet)
}

func deploymentFor(app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, name, image, track string, replicas int32) *appsv1.Deployment {
	labels := workloadLabels(app, track)
	annotations := map[string]string{
		"prometheus.io/scrape": "true",
		"prometheus.io/port":   strconv.Itoa(int(spec.Port)),
		"prometheus.io/path":   "/metrics",
	}
	for k, v := range spec.PodAnnotations {
		annotations[k] = v
	}
	env := []corev1.EnvVar{
		{Name: "GRAVITY_APP", Value: app.Name},
		{Name: "GRAVITY_NAMESPACE", ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.namespace"}}},
		{Name: "GRAVITY_TRACK", Value: track},
		{Name: "GRAVITY_VERSION", Value: image},
	}
	env = append(env, spec.Env...)

	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.Namespace, Labels: labels},
		Spec: appsv1.DeploymentSpec{
			Replicas: int32Ptr(replicas),
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{
				AppLabel:   app.Name,
				TrackLabel: track,
			}},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: labels, Annotations: annotations},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name:            "app",
						Image:           image,
						ImagePullPolicy: corev1.PullIfNotPresent,
						Ports:           []corev1.ContainerPort{{Name: "http", ContainerPort: spec.Port}},
						Env:             env,
						ReadinessProbe: &corev1.Probe{
							ProbeHandler:        corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/readyz", Port: intstr.FromInt32(spec.Port)}},
							InitialDelaySeconds: 1,
							PeriodSeconds:       3,
							TimeoutSeconds:      2,
							FailureThreshold:    3,
						},
						LivenessProbe: &corev1.Probe{
							ProbeHandler:        corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/healthz", Port: intstr.FromInt32(spec.Port)}},
							InitialDelaySeconds: 5,
							PeriodSeconds:       10,
							TimeoutSeconds:      2,
							FailureThreshold:    3,
						},
						Resources: spec.Resources,
					}},
				},
			},
			Strategy: appsv1.DeploymentStrategy{
				Type: appsv1.RollingUpdateDeploymentStrategyType,
				RollingUpdate: &appsv1.RollingUpdateDeployment{
					MaxUnavailable: intstrPtr(0),
					MaxSurge:       intstrPtr(1),
				},
			},
			RevisionHistoryLimit: int32Ptr(RevisionHistoryLimit),
		},
	}
}

func (r *GravityAppReconciler) deploymentState(ctx context.Context, namespace, name string) (ready, updated int32, err error) {
	var dep appsv1.Deployment
	if err := r.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &dep); err != nil {
		if apierrors.IsNotFound(err) {
			return 0, 0, nil
		}
		return 0, 0, err
	}
	return dep.Status.ReadyReplicas, dep.Status.UpdatedReplicas, nil
}

func (r *GravityAppReconciler) deleteDeployment(ctx context.Context, app *gravityv1.GravityApp, name string) error {
	var dep appsv1.Deployment
	if err := r.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: name}, &dep); err != nil {
		if apierrors.IsNotFound(err) {
			return nil
		}
		return err
	}
	if !metav1.IsControlledBy(&dep, app) {
		return fmt.Errorf("refusing to delete deployment %s: not controlled by %s", name, app.Name)
	}
	policy := metav1.DeletePropagationBackground
	if err := r.Delete(ctx, &dep, client.PropagationPolicy(policy)); err != nil && !apierrors.IsNotFound(err) {
		return fmt.Errorf("delete deployment %s: %w", name, err)
	}
	return nil
}

// --- service helpers --------------------------------------------------

func (r *GravityAppReconciler) ensureServices(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec) error {
	main, err := r.ensureService(ctx, app, spec, app.Name, map[string]string{AppLabel: app.Name}, true)
	if err != nil {
		return err
	}
	app.Status.ServiceName = main.Name
	if _, err := r.ensureService(ctx, app, spec, stableName(app), map[string]string{AppLabel: app.Name, TrackLabel: gravityv1.TrackStable}, false); err != nil {
		return err
	}
	if _, err := r.ensureService(ctx, app, spec, canaryName(app), map[string]string{AppLabel: app.Name, TrackLabel: gravityv1.TrackCanary}, false); err != nil {
		return err
	}
	return nil
}

func (r *GravityAppReconciler) ensureService(ctx context.Context, app *gravityv1.GravityApp, spec gravityv1.GravityAppSpec, name string, selector map[string]string, preserveTrack bool) (*corev1.Service, error) {
	desired := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: app.Namespace, Labels: workloadLabels(app, "")},
		Spec: corev1.ServiceSpec{
			Type:     corev1.ServiceTypeClusterIP,
			Selector: selector,
			Ports: []corev1.ServicePort{{
				Name:       "http",
				Port:       spec.ServicePort,
				TargetPort: intstr.FromInt32(spec.Port),
				Protocol:   corev1.ProtocolTCP,
			}},
		},
	}

	var existing corev1.Service
	err := r.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: name}, &existing)
	if apierrors.IsNotFound(err) {
		if err := controllerutil.SetControllerReference(app, desired, r.Scheme); err != nil {
			return nil, err
		}
		if err := r.Create(ctx, desired); err != nil {
			return nil, fmt.Errorf("create service %s: %w", name, err)
		}
		return desired, nil
	}
	if err != nil {
		return nil, err
	}
	if !metav1.IsControlledBy(&existing, app) {
		return nil, fmt.Errorf("service %s already exists and is not controlled by GravityApp %s", name, app.Name)
	}

	if preserveTrack && app.Spec.Effective().Strategy == gravityv1.StrategyBlueGreen {
		// Preserve an in-flight cutover; the controller sets this label when
		// it shifts traffic.
		if track, ok := existing.Spec.Selector[TrackLabel]; ok && (track == gravityv1.TrackGreen || track == gravityv1.TrackStable) {
			desired.Spec.Selector[TrackLabel] = track
		}
	}

	if !reflect.DeepEqual(existing.Spec.Selector, desired.Spec.Selector) ||
		!reflect.DeepEqual(existing.Spec.Ports, desired.Spec.Ports) ||
		!reflect.DeepEqual(existing.Labels, desired.Labels) {
		existing.Spec.Selector = desired.Spec.Selector
		existing.Spec.Ports = desired.Spec.Ports
		existing.Labels = desired.Labels
		if err := r.Update(ctx, &existing); err != nil {
			return nil, fmt.Errorf("update service %s: %w", name, err)
		}
	}
	return &existing, nil
}

func (r *GravityAppReconciler) setServiceTrack(ctx context.Context, app *gravityv1.GravityApp, track string) error {
	var svc corev1.Service
	if err := r.Get(ctx, client.ObjectKey{Namespace: app.Namespace, Name: app.Name}, &svc); err != nil {
		return err
	}
	if svc.Spec.Selector == nil {
		svc.Spec.Selector = map[string]string{}
	}
	if svc.Spec.Selector[TrackLabel] == track {
		return nil
	}
	svc.Spec.Selector[TrackLabel] = track
	if err := r.Update(ctx, &svc); err != nil {
		return fmt.Errorf("update service %s selector: %w", app.Name, err)
	}
	return nil
}

// --- status helpers ---------------------------------------------------

func (r *GravityAppReconciler) patchStatus(ctx context.Context, app *gravityv1.GravityApp, before *gravityv1.GravityApp) error {
	if err := r.Status().Patch(ctx, app, client.MergeFrom(before)); err != nil {
		return fmt.Errorf("patch status: %w", err)
	}
	return nil
}

func (r *GravityAppReconciler) setPhase(app *gravityv1.GravityApp, phase, message string) {
	app.Status.Phase = phase
	app.Status.Message = message
}

func (r *GravityAppReconciler) setCondition(app *gravityv1.GravityApp, condType string, status metav1.ConditionStatus, reason, message string) {
	meta.SetStatusCondition(&app.Status.Conditions, metav1.Condition{
		Type:               condType,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: app.Generation,
	})
}

func (r *GravityAppReconciler) recordHistory(app *gravityv1.GravityApp, image string, started metav1.Time, outcome, reason string, now time.Time) {
	completed := metav1.NewTime(now)
	record := gravityv1.RevisionRecord{
		Image:       image,
		StartedAt:   started,
		CompletedAt: &completed,
		Outcome:     outcome,
		Reason:      reason,
	}
	app.Status.History = append([]gravityv1.RevisionRecord{record}, app.Status.History...)
	limit := int(app.Spec.Effective().HistoryLimit)
	if limit > 0 && len(app.Status.History) > limit {
		app.Status.History = app.Status.History[:limit]
	}
}

func (r *GravityAppReconciler) event(app *gravityv1.GravityApp, eventType, reason, message string) {
	if r.Recorder == nil {
		return
	}
	r.Recorder.Event(app, eventType, reason, message)
}

func (r *GravityAppReconciler) cleanup(ctx context.Context, app *gravityv1.GravityApp) error {
	logger := log.FromContext(ctx)
	var deployments appsv1.DeploymentList
	if err := r.List(ctx, &deployments, client.InNamespace(app.Namespace), client.MatchingLabels{ManagedLabel: "true", AppLabel: app.Name}); err != nil {
		return err
	}
	for i := range deployments.Items {
		dep := &deployments.Items[i]
		if err := r.deleteDeployment(ctx, app, dep.Name); err != nil {
			logger.Error(err, "failed to delete deployment during cleanup", "deployment", dep.Name)
			return err
		}
	}
	var services corev1.ServiceList
	if err := r.List(ctx, &services, client.InNamespace(app.Namespace), client.MatchingLabels{ManagedLabel: "true", AppLabel: app.Name}); err != nil {
		return err
	}
	for i := range services.Items {
		svc := &services.Items[i]
		if !metav1.IsControlledBy(svc, app) {
			continue
		}
		if err := r.Delete(ctx, svc); err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("delete service %s: %w", svc.Name, err)
		}
	}
	return nil
}

// --- small utilities ---------------------------------------------------

func workloadLabels(app *gravityv1.GravityApp, track string) map[string]string {
	labels := map[string]string{
		NameLabel:      app.Name,
		ManagedByLabel: ManagedByValue,
		AppLabel:       app.Name,
		ManagedLabel:   "true",
	}
	if track != "" {
		labels[TrackLabel] = track
	}
	return labels
}

// splitReplicas converts a traffic weight into replica counts. The ratio is
// approximate by design: see the README limitations.
func splitReplicas(total, weight int32) (stable, candidate int32) {
	if weight <= 0 {
		return total, 0
	}
	if weight >= 100 {
		return 0, total
	}
	candidate = int32(math.Ceil(float64(total) * float64(weight) / 100.0))
	if candidate < 1 {
		candidate = 1
	}
	if candidate > total-1 {
		candidate = total - 1
	}
	return total - candidate, candidate
}

// rolloutBudget bounds a whole release: every step pause, every analysis
// window, plus time for pods to start and for the stable rollout at the end.
func rolloutBudget(spec gravityv1.GravityAppSpec) time.Duration {
	var budget time.Duration
	steps := spec.Canary.Steps
	if spec.Strategy == gravityv1.StrategyBlueGreen || len(steps) == 0 {
		steps = []gravityv1.CanaryStep{{Pause: metav1.Duration{Duration: 30 * time.Second}, Analysis: true}}
	}
	failures := spec.SLO.FailureLimit
	if failures < 1 {
		failures = 1
	}
	for _, step := range steps {
		budget += nonZero(step.Pause.Duration, 30*time.Second)
		if step.Analysis {
			budget += time.Duration(failures) * nonZero(spec.SLO.AnalysisInterval.Duration, 10*time.Second)
		}
	}
	budget += nonZero(spec.SLO.AnalysisTimeout.Duration, time.Minute)
	return budget + 5*time.Minute
}

func nonZero(d, fallback time.Duration) time.Duration {
	if d <= 0 {
		return fallback
	}
	return d
}

func untilDeadline(now time.Time, deadline *metav1.Time) time.Duration {
	if deadline == nil {
		return readyRequeue
	}
	d := deadline.Time.Sub(now)
	if d < time.Second {
		return time.Second
	}
	return d
}

func boolCond(ok bool) metav1.ConditionStatus {
	if ok {
		return metav1.ConditionTrue
	}
	return metav1.ConditionFalse
}

func timePtr(t time.Time) *metav1.Time {
	mt := metav1.NewTime(t)
	return &mt
}

func int32Ptr(v int32) *int32 { return &v }

func intstrPtr(v int32) *intstr.IntOrString {
	s := intstr.FromInt32(v)
	return &s
}

func newReleaseID() string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(buf)
}
