# Architecture

**English** | [العربية](ar/architecture.md)

Gravity is a controller-runtime operator. One `GravityApp` names a stateless
HTTP image and the rules for releasing it. The operator owns a stable
Deployment and Service, creates a second Deployment while a release is in
flight, and gates promotion on samples read from Prometheus.

## Objects

For a `GravityApp` named `sample`:

| Object | Owner | Purpose |
|---|---|---|
| `Deployment/sample-stable` | Gravity | the version serving production traffic |
| `Deployment/sample-canary` | Gravity | the candidate during a canary release |
| `Deployment/sample-green` | Gravity | the candidate during a blue/green release |
| `Service/sample` | Gravity | the service users call; selects every track by `gravity.sifr.dev/app` |
| `Service/sample-stable` | Gravity | direct access to the stable track |
| `Service/sample-canary` | Gravity | direct access to the canary track |

Every workload carries `gravity.sifr.dev/app`, `gravity.sifr.dev/track`,
`gravity.sifr.dev/managed=true`, `app.kubernetes.io/name` and
`app.kubernetes.io/managed-by=gravity`. Pods are annotated for Prometheus
scraping on the application port. The container receives `GRAVITY_APP`,
`GRAVITY_NAMESPACE`, `GRAVITY_TRACK` and `GRAVITY_VERSION`; the bundled sample
app uses those values for its metric labels.

The CRD is `gravityapps.gravity.sifr.dev`, version `v1alpha1`, namespaced, with
the `status` subresource and short names `gapp` and `gravity`.

## Reconcile loop

`Reconcile` adds a finalizer, calls the state machine, then patches the status
subresource only when the status changed. The patch is a merge from the copy
taken before the state machine ran, so unchanged fields are not sent.

The state machine runs these checks in order:

1. `spec.Effective()` applies defaults in memory. `spec.Validate()` rejects an
   empty image, fewer than one replica, an unknown strategy, invalid ports, a
   decreasing canary weight, an out-of-range error threshold, `failureLimit`
   below one and a non-positive window. An invalid spec sets phase `Failed` and
   writes no workloads.
2. Services are created or converged before any Deployment.
3. With no `status.stableImage`, the first version is deployed as stable and
   becomes `Healthy` when `readyReplicas >= replicas`.
4. With a release in `status.release`, the release state machine runs.
5. With `status.stableImage != spec.image`, a new release starts, unless
   `spec.image` equals `status.lastFailedImage`; that image is held in
   `Degraded` until the spec changes.
6. Otherwise the steady state converges the stable Deployment, removes leftover
   canary and green Deployments, and reports `Healthy` when every stable replica
   is ready.

Deployment convergence compares the fields Gravity owns: image, pull policy,
ports, environment, resources, probe handlers, labels and scrape annotations. It
merges the first container field by field instead of replacing the pod template,
so extra sidecars stay in place.

## Release state machine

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

`Pausing` does not start the dwell timer until the candidate Deployment has all
of its replicas ready for that step. While pods are starting, the step deadline
is pushed forward, so a slow image pull does not consume the analysis window.
A step with `analysis: false` advances without a Prometheus query.

`Analyzing` gives the step `slo.analysisTimeout` to produce a conclusive
passing sample. The first passing sample advances the step and resets
`consecutiveFailures`. A breaching sample increments the counter and sets the
`SLOBreached` condition; a passing sample clears it.

`Promoting` detects whether the stable Deployment is already on the release
image before deciding that the rollout is complete. `Healthy` is written only
when `readyReplicas >= spec.replicas`, `updatedReplicas >= spec.replicas` and
`status.observedGeneration >= metadata.generation`. Old pods that are still
ready do not satisfy the check.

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

A blue/green failure restores the Service selector to `stable` before deleting
the green Deployment.

### Traffic weights

Canary traffic is split by replica count behind one Service. For a total `N` and
a weight `W` between 1 and 99, the candidate gets
`ceil(N * W / 100)`, clamped to at least one and at most `N - 1`; the stable
track gets the rest. With `N = 1` the candidate gets zero replicas, so a canary
release on a single replica does not create a candidate. At `W = 100` the
candidate gets every replica.

The split is a ratio of ready endpoints, not a request-level router. The Service
does not know about percentages; kube-proxy distributes across whatever pods the
selector matches.

## Rollback trigger

Three events call `failRelease`:

1. `consecutiveFailures >= slo.failureLimit`. A passing sample resets the
   counter, so the limit counts consecutive breaches.
2. The analysis deadline expires without a conclusive passing sample. This
   includes the case where Prometheus never answered.
3. The whole-release budget expires. `rolloutBudget` is the sum of every step
   pause, `failureLimit * analysisInterval` for every analysed step, one
   `analysisTimeout`, plus five minutes for pod startup and the stable rollout.

A Prometheus query error is not a breach and not a pass. The controller logs the
error, emits an `AnalysisError` event and requeues. The release stays parked
until a sample passes or the analysis deadline expires, which then calls
`failRelease`. A failed query can delay a rollout; it cannot promote one.

`failRelease` performs the same steps for every trigger:

1. For blue/green, set the Service selector back to `stable`.
2. Ensure the stable Deployment runs `status.stableImage` at full replica count.
3. Delete the canary and green Deployments.
4. Clear the in-flight release and target image.
5. Set `status.lastFailedImage` and `status.lastFailureReason`, increment
   `status.rollbackCount`, and prepend a `rolledBack` entry to `status.history`.
6. Set phase `Degraded` and conditions `Progressing=False/Reason=RolledBack`,
   `SLOBreached=True`, `RolledBack=True/AutomaticRollback`, and `Available` from
   the number of ready stable pods.

When `spec.rollbackOnFailure` is `false`, a breach sets `Degraded` and leaves the
candidate in place. This is a deliberate manual mode, not the default.

## SLO gates

Every sample is three PromQL queries against the candidate track:

| Gate | Default expression | Decision |
|---|---|---|
| Error rate | `sum(rate(gravity_http_requests_total{namespace, gravity_app, track, code=~"5.."}[window])) / clamp_min(sum(rate(...[window])), 0.000001)` | fraction, must be `<= errorRateThreshold` |
| p99 latency | `histogram_quantile(0.99, sum(rate(gravity_http_request_duration_seconds_bucket{...}[window])) by (le)) * 1000` | milliseconds, must be `<= latencyP99ThresholdMs` |
| Request volume | `sum(increase(gravity_http_requests_total{...}[window]))` | must be `>= minRequests` |

The templates are expanded with `{{.Namespace}}`, `{{.App}}`, `{{.Track}}` and
`{{.Window}}`. A query that returns no series reads as zero. A query that returns
more than one series is an error, because Gravity expects a single aggregate.

`spec.slo.queries` replaces any of the three templates per app. The Prometheus
client is cached by endpoint and query set, with a ten second default timeout
set by `-prometheus-timeout`.

## Failure modes and status

| Phase | Meaning |
|---|---|
| `Initializing` | the first stable Deployment exists and is not fully ready |
| `Progressing` | a release is in flight, or the stable Deployment is scaling |
| `Healthy` | every configured replica is ready on the stable image |
| `Degraded` | a release was rolled back, or a failed image is being held |
| `Failed` | the spec is invalid |

Conditions are `Available`, `Progressing`, `SLOBreached` and `RolledBack`. Every
condition carries `observedGeneration`. Events cover `ReleaseStarted`,
`DeploymentCreated`, `DeploymentUpdated`, `StepAdvanced`, `ReleaseSuperseded`,
`SLOBreach`, `AnalysisError`, `RolledBack` and `ReleasePromoted`.

Deletion is handled by a finalizer that deletes the Deployments and Services
Gravity controls before the `GravityApp` is removed.

## Concurrency

The manager uses controller-runtime's default single worker for the
`GravityApp` controller. `-leader-elect` is available and uses the lease
`gravity.sifr.dev`. The RBAC and the watch are cluster-wide.

## Related

- [Verification](verification.md)
- [Limits](limits.md)
