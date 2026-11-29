# Gravity

<img src="assets/negative-mark.svg" alt="Negative" width="64" height="64">

**English** | [العربية](README.ar.md)

SLO-gated progressive delivery for Kubernetes: a Go operator that rolls a stateless web workload through canary or blue/green steps and rolls it back automatically when error rate or latency breaches its gates.

[![CI](https://github.com/Sifr-Dev/Gravity/actions/workflows/ci.yml/badge.svg)](https://github.com/Sifr-Dev/Gravity/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

## What it is

Gravity is a Kubernetes operator built with controller-runtime. A `GravityApp`
custom resource names an image, a replica count, the traffic steps to walk and
the SLO thresholds that must hold. The operator creates the Deployments and
Services, advances the canary step by step, queries Prometheus before each
promotion, and reverts to the last known good image when the gates fail. Status
is written only from observed state: a release is never reported `Healthy`
before every pod runs the new image.

The repository ships the CRD, the operator, a Helm chart (with optional
Prometheus Operator monitors, a local Prometheus and an OpenTelemetry
collector), a Terraform module that provisions a kind cluster and the Helm
release, SLO burn-rate alerts, a Grafana dashboard and a demo workload with a
fault-injection endpoint.

## Current capabilities

Implemented and tested in this repository:

- **`GravityApp` CRD** — spec for image, replicas, canary steps, SLO gates and
  rollback policy; status with `phase`, `observedGeneration`, conditions,
  release progress, per-release analysis, history and rollback count.
  See `charts/gravity/crds/gravityapp-crd.yaml` and
  `api/v1alpha1/gravityapp_types.go`.
- **Reconciliation of Deployments and Services** — stable and candidate
  workloads with readiness/liveness probes, Prometheus scrape annotations,
  distinct labels per track and owner references.
  See `internal/controller/gravityapp_controller.go`.
- **Canary progression** — steps at 25/50/100% with configurable dwell time,
  replica-ratio traffic split and per-step Prometheus analysis.
- **Blue/green progression** — a green Deployment at full size, an SLO-gated
  Service selector cutover, then promotion of the stable Deployment.
- **SLO evaluation** — error-rate and p99-latency gates queried from the
  Prometheus HTTP API, with `minRequests` (inconclusive below the threshold),
  `failureLimit` consecutive breaches and a bounded analysis timeout.
- **Automatic rollback** — the candidate is deleted, traffic returns to the
  stable version, the Service selector is restored for blue/green, and the
  failed image is recorded so it is not retried until the spec changes.
- **Fail closed on observability outages** — a Prometheus error never
  promotes a release; the release stays parked until the analysis deadline,
  then rolls back.
- **Truthful status** — `Available`, `Progressing`, `SLOBreached` and
  `RolledBack` conditions; release phase and step; last sample with the
  measured values; revision history with `promoted` / `rolledBack` outcomes.
- **Helm chart** — CRD, RBAC, operator Deployment, metrics Service,
  ServiceMonitor, PodMonitor, PrometheusRule, a single-replica local
  Prometheus and an OpenTelemetry Collector. Chart tests in
  `scripts/check-chart.sh` (assert based) and `charts/gravity/tests/`
  (helm-unittest suites).
- **Terraform module** — kind cluster, namespace, Helm release and image
  loading. See `terraform/`.
- **Observability assets** — recording rules, four alerts, a nine-panel
  Grafana dashboard, and a collector pipeline for traces, metrics and logs.
- **Demo workload** — an instrumented Go HTTP service with Prometheus
  metrics, OTLP/HTTP trace export and a `/inject` fault endpoint, plus a
  load generator used by the rollback demo.

## Architecture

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

Reconcile loop, per release:

1. Ensure the stable Deployment and Services exist.
2. On a new image, create the candidate Deployment at the first step's weight.
3. Wait for the candidate pods to be ready, dwell for the step pause, then
   query Prometheus for the candidate track.
4. Pass → advance; breach `failureLimit` times or exceed the analysis timeout
   → roll back; inconclusive → sample again.
5. After the last step, update the stable Deployment and wait for every pod to
   be on the new template before reporting `Healthy`.

## Quick start (kind)

Prerequisites: Docker (or Podman), `kind`, `kubectl`, `helm` 3.14+ and Go 1.23+.

```bash
make images                 # build operator, sample app (1.0.0, 2.0.0, faulty 3.0.0), loadgen
./scripts/kind-up.sh        # create the "gravity" kind cluster
./scripts/deploy-local.sh   # helm install + local Prometheus + loadgen + sample GravityApp
kubectl get gravityapps -w  # phase, weight, rollbacks
```

Run the failure demo:

```bash
./scripts/demo.sh | tee evidence/demo.txt
```

The script promotes `sample-app:2.0.0`, then rolls out `sample-app:3.0.0`
(built with a 90% 5xx rate and 700 ms latency). The canary analysis breaches
both gates and Gravity rolls back to the previous version.

Manual version of the same flow:

```bash
kubectl patch gravityapp sample --type=merge \
  -p '{"spec":{"image":"gravity/sample-app:2.0.0"}}'
kubectl get gapp sample -o jsonpath='{.status.phase} {.status.candidateWeight}{"\n"}'

kubectl patch gravityapp sample --type=merge \
  -p '{"spec":{"image":"gravity/sample-app:3.0.0"}}'
kubectl wait --for=condition=RolledBack=true gapp/sample --timeout=300s
kubectl get gapp sample -o jsonpath='{.status.phase}{"\n"}{.status.lastFailureReason}{"\n"}'
```

## Verification

Commands run on this machine (Arch Linux, kernel 7.3.4, Go 1.27.4, Helm 4.3.2,
Terraform 1.17.2, kind 0.33.0, kubectl 1.37.3, Kubernetes v1.37.0):

| Check | Command | Observed result |
|---|---|---|
| Format | `gofmt -l .` | no output |
| Vet | `go vet ./...` | pass |
| Build | `go build ./...` | pass |
| Unit tests | `go test ./... -count=1` | 4 packages ok; 26 test functions, 32 cases |
| Race detector | `go test ./... -race -count=1` | 4 packages ok |
| Chart lint | `helm lint charts/gravity` | 1 chart linted, 0 failed |
| Chart render | `helm template gravity charts/gravity --include-crds` | 6 objects; 18 with every component |
| Chart assertions | `./scripts/check-chart.sh` | passed: 17 helm-unittest cases, 3 render modes |
| Chart unit tests | `helm unittest charts/gravity` | 4 suites, 17 tests passed |
| Terraform format | `terraform -chdir=terraform fmt -check -recursive` | pass |
| Terraform validate | `terraform -chdir=terraform validate` | pass |
| Manifests | `python3 scripts/validate-manifests.py` | 8 YAML files, 9 dashboard panels, 4 alerts |
| Prometheus rules | `promtool check rules observability/prometheus/rules.yaml` | SUCCESS: 6 rules found |
| Prometheus config | `promtool check config` on the chart-rendered `prometheus.yml` | valid, 1 rule file, 6 rules |
| Dashboard queries | every panel expression evaluated on Prometheus 2.55.1 | 8/8 parsed, 0 errors |
| OTel collector | `otelcol-contrib validate` on the standalone and rendered configs | both valid (v0.111.0) |
| Cluster deploy | `./scripts/deploy-local.sh` | kind v1.37.0, operator 1/1, app Healthy 4/4 |
| Canary promotion | `./scripts/demo.sh` | 1.0.0 → 2.0.0 through 25/50/100% steps |
| SLO rollback | `./scripts/demo.sh` | 3.0.0 rolled back at 84.2% errors / 995 ms p99 |

Raw output lives in [`evidence/`](evidence/):
`local-verify.txt` (toolchain checks), `cluster-info.txt` (cluster and
operator), `deploy.txt` (Helm install and first rollout), `demo.txt` (canary
promotion, forced SLO breach, rollback, Prometheus measurements).

### Deployment evidence

> **Status:** deployment is **VERIFIED on the current host** after the system
> upgrade. The earlier kernel/module mismatch was resolved by rebooting into
> `7.3.6-zen1-1-zen`; the transcript of the old blocker is kept in
> [`evidence/environment-blocker.txt`](evidence/environment-blocker.txt).
> On 2026-11-29, with Docker 29.10.1, kind and kubectl installed, the images
> were rebuilt, loaded into the `kind-gravity` cluster, the chart installed,
> the sample workload deployed, and `./scripts/demo.sh` captured a real
> 2.0.0 promotion followed by an SLO-gated rollback of the faulty 3.0.0.
> The verbatim transcript is
> [`evidence/deploy-verified.txt`](evidence/deploy-verified.txt): rollback
> condition `RolledBack`, 2 rollbacks, and peak canary error ratio 0.876 /
> p99 0.995 from Prometheus. All non-cluster checks also pass on this host.

The cluster was created with `kind` using Docker 29.10.1 and the
`kindest/node:v1.37.0` image. The operator ran as a single replica.

Healthy rollout of the first version:

```
NAME     PHASE     STABLE                     TARGET   WEIGHT   ROLLBACKS   AGE
sample   Healthy   gravity/sample-app:1.0.0                                 4s
deployment.apps/sample-stable   4/4   4   4
```

Promotion to `2.0.0` (step 1 gate: `within SLO ... p99 5.0ms ... over 192
requests`, step 2 gate over 380 requests, then `ReleasePromoted`):

```
sample   Healthy   gravity/sample-app:2.0.0                                 90s
sample-stable   4/4   4   4
```

Rollout of the faulty `3.0.0` build and the resulting rollback:

```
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

Peak canary measurements from the in-cluster Prometheus over the failed
release: error ratio `0.8421`, p99 `0.995s`; no stable 5xx series was observed.
The canary Deployment was removed and the Service returned to four `2.0.0`
pods.

## Repository map

```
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

## How the SLO gates work

Every sample queries three PromQL expressions against the candidate's track
label (`stable`, `canary` or `green`):

- `gravity_http_requests_total{code=~"5.."}` / all requests → error rate,
- `histogram_quantile(0.99, ... gravity_http_request_duration_seconds_bucket)`
  → p99 latency in milliseconds,
- `increase(...)` → request volume for the `minRequests` check.

A sample is **inconclusive** below `minRequests`, **passing** when both values
are within their thresholds and **breaching** otherwise. `failureLimit`
consecutive breaches trigger rollback; a single passing sample resets the
counter. The queries are overridable per app through `spec.slo.queries`.

## Limitations

- **Approximate traffic weights.** Canary traffic is split by replica ratio
  behind one Service, not by a proxy or service mesh. Weights are indicative;
  with `replicas: 1` no candidate is created (the split protects the stable
  pod), and with small replica counts the granularity is coarse. Exact
  percentage routing, header/cookie affinity and per-request splitting are not
  implemented.
- **One metric backend.** Only Prometheus over its HTTP API is implemented.
  There is no multi-cluster querying, no Thanos/Cortex remote-read support and
  no metrics baseline comparison between stable and canary beyond the
  per-track query.
- **No admission webhook.** Defaults described in the CRD are applied by the
  controller, not the API server; `kubectl get -o yaml` shows the user's
  values, while status reflects the effective ones. Invalid specs are reported
  in status rather than rejected at admission.
- **CRD and deepcopy are hand-maintained.** They were written to match the Go
  types and covered by tests, but are not regenerated by `controller-gen` in
  this environment.
- **Cluster-scoped operator.** RBAC and the watch are cluster-wide; there is no
  namespace-scoped mode. Leader election exists but was only exercised as a
  single replica.
- **No HA Prometheus.** The bundled Prometheus is a single replica with an
  `emptyDir`; it is for local evaluation, not production.
- **OpenTelemetry scope.** The sample app exports traces (OTLP/HTTP JSON) and
  structured logs carrying trace IDs. The operator itself does not emit OTel
  traces; its metrics are controller-runtime's Prometheus metrics. The
  collector's OTLP metrics/logs pipelines are configured but the demo does not
  push application logs or metrics through them.
- **No e2e envtest.** Unit tests use the fake client. No control-plane
  binaries (`setup-envtest`) were downloaded, so admission/defaulting and
  Deployment controller behaviour are not exercised in-process.
- **Demo fault injection.** The `/inject` endpoint and the faulty `3.0.0`
  image are deliberately unauthenticated test aids. Never expose them.
- **No PodDisruptionBudget, HPA or network policy** is created for workloads.

## Roadmap (NOT IMPLEMENTED)

- Exact traffic splitting through a lightweight router or Gateway API.
- Stable-vs-canary comparative analysis and multi-window burn-rate gating.
- Admission webhook for validation and server-side defaulting.
- Namespace-scoped operation and a tested multi-replica leader election.
- Automatic `controller-gen` regeneration check in CI.
- OTel metrics/logs pipelines from the workload and operator traces.
- e2e tests with envtest and a kind-based GitHub Actions job.
- Image signing, SBOM generation and policy enforcement.

## License

MIT — see [LICENSE](LICENSE).
