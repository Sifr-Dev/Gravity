# Limits

**English** | [العربية](ar/limits.md)

Gravity is deliberately narrow. This page lists what it does not do so the
safety guarantee is read with the right boundary.

## One cluster

The manager watches a single cluster. The watch, the RBAC and the Service and
Deployment access are cluster-wide. There is no namespace-scoped mode, no
multi-cluster query and no fleet controller. A `GravityApp` can only roll out
workloads in its own namespace.

Leader election exists (`-leader-elect`) but every recorded run used one
operator replica. A multi-replica deployment has not been exercised against the
API server.

## Prometheus is required

Prometheus is the only metrics backend. The client speaks the HTTP query API and
expects one aggregate value per query. There is no support for Thanos, Cortex,
VictoriaMetrics-specific APIs, remote read or multi-cluster querying.

A missing series is read as zero. Below `slo.minRequests` that sample is
inconclusive, so a workload that is not scraped never passes a gate; the release
rolls back at the analysis deadline instead of promoting. The workload must
carry the `gravity_http_requests_total` counter and
`gravity_http_request_duration_seconds` histogram with the labels Gravity
queries, or `spec.slo.queries` must point at equivalent series. The bundled
sample app is one implementation of those metrics, not a requirement on the
server framework.

## Approximate traffic weights

Canary traffic is split by replica count behind one Service. The percentages in
`spec.canary.steps[].weight` are inputs to an integer replica split, not
request-level routing.

- The candidate gets `ceil(replicas * weight / 100)`, at least one replica and
  at most `replicas - 1`; the stable track gets the remainder.
- `replicas: 1` produces no candidate. A canary release with one replica does
  not run.
- Small replica counts are coarse. Four replicas cannot express 10% or 33%
  accurately.
- At weight 100 the stable track is scaled to zero before the stable Deployment
  is updated. Traffic is on the candidate during that window.
- There is no proxy, service mesh, Gateway API integration, header or cookie
  affinity, or per-request split. The Service does not know the intended
  percentage.

## The final canary step is not gated by default

The default steps are 25%, 50% and 100%. The 100% step has `analysis: false`, so
Gravity does not query Prometheus at full traffic before updating the stable
Deployment. The promotion still waits for every stable pod to be ready on the
new image, but a bad image can serve 100% of traffic during that final step. Set
`analysis: true` on the last step to gate it.

## Rollback restores desired state, not instant capacity

A rollback deletes the candidate Deployment and scales the stable Deployment
back to the last good image. It does not keep a warm pool of standby pods. The
stable pods have to be scheduled and become ready, so there is a window with
reduced capacity. The recorded run shows `sample-stable 3/4` immediately after
a rollback. Terminating candidate pods also drop in-flight requests.

A rollback cannot recover a cluster that cannot schedule pods, and it cannot
undo external side effects of the failed image, such as migrations or messages
already sent.

## Manual mode removes the automatic guarantee

With `spec.rollbackOnFailure: false`, a breach sets phase `Degraded` and leaves
the candidate in place with its share of traffic. This is useful for a human
decision, but it is not the default and it does not provide the automatic
rollback guarantee.

## No admission webhook

Defaults are applied by the controller in memory. `kubectl get -o yaml` shows
the stored spec, while status reflects effective values. Invalid specs are
reported in status with phase `Failed` instead of being rejected by the API
server. The CRD schema covers types and ranges; `spec.Validate()` covers the
rest.

The CRD and deepcopy code are maintained by hand to match the Go types. CI does
not run a `controller-gen` drift check, so a type change and a CRD change must be
kept in step manually.

## No production data plane

Gravity creates Deployments and Services and nothing else. It does not create:

- a PodDisruptionBudget, HPA or vertical autoscaler
- a NetworkPolicy
- an Ingress, Gateway or HTTPRoute
- a PodSecurityPolicy or admission policy
- a backup, migration or schema job

It also does not verify image signatures, generate an SBOM or enforce a registry
policy. The image string in the spec is used as written; a mutable tag is
resolved by the kubelet at pull time.

## Not a general rollout controller

Gravity targets stateless HTTP workloads that expose a readiness endpoint and
Prometheus metrics. It does not support StatefulSets, DaemonSets, Jobs, CRD
workloads, non-HTTP protocols, or workloads that need persistent volumes. The
Service is always `ClusterIP`, the container port is a single HTTP port, and the
workload probes are fixed to `/readyz` and `/healthz`.

There is no stable-versus-canary comparative analysis and no multi-window
burn-rate gate in the controller. The Prometheus rules in `observability/` add
recording rules and alerts for operators, but the release decision uses the
single-track queries described in [Architecture](architecture.md).

## OpenTelemetry scope

The sample app exports OTLP/HTTP JSON traces and structured logs carrying trace
IDs. The operator itself does not emit OTel traces; its metrics are
controller-runtime's Prometheus metrics. The bundled collector configuration
contains metrics and logs pipelines, but the demo does not push application
metrics or logs through them. There is no trace-based gate.

## Local components are not production components

The chart's bundled Prometheus is a single replica with an `emptyDir` and a
short retention. It exists so the kind demo can run without an external
monitoring stack. It has no high availability, no persistent volume and no
long-term storage. The same applies to the bundled OTel Collector and the
sample workload's `/inject` endpoint, which is unauthenticated by design and
must never be exposed.

## Versioning

The CRD is `v1alpha1`. Field names can change before `v1`. The module is at
`v0.2.0`; the published tag includes the root `go install` command, so
`go install github.com/Sifr-Dev/Gravity@latest` builds the manager. See
[Verification](verification.md).

## Related

- [Architecture](architecture.md)
- [Verification](verification.md)
