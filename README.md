<p align="center"><img src="assets/brand/product.svg" alt="Gravity" width="64" height="64"></p>

# Gravity

**English** | [العربية](README.ar.md)

Gravity is a Kubernetes operator for stateless web applications. You declare a
`GravityApp` with the image, the replica count, the traffic steps and the SLO
limits. Gravity creates the Deployments and Services, moves the canary forward,
reads the error rate and p99 latency from Prometheus before each promotion, and
returns to the last image that passed when a gate fails.

[![CI](https://github.com/Sifr-Dev/Gravity/actions/workflows/ci.yml/badge.svg)](https://github.com/Sifr-Dev/Gravity/actions/workflows/ci.yml)
[![Go](https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go)](go.mod)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)

It is built for platform and SRE teams that already run Prometheus and want
gated rollouts on one Kubernetes cluster without a service mesh. It is not a
traffic router, a multi-cluster controller or a replacement for Argo Rollouts.

Requires Kubernetes 1.27 or newer and Prometheus. Building needs Go 1.23 or
newer. The local flow needs Docker or Podman, kind, kubectl and Helm 3.14 or
newer.

## The safety guarantee

Gravity never reports a release `Healthy` unless the cluster is running it, and
it never promotes a release whose gates have not passed. The guarantee has four
parts, each enforced by the reconcile loop in
`internal/controller/gravityapp_controller.go`:

1. **A gate passes on evidence.** At every canary step with `analysis: true`,
   and at the blue/green gate, the operator queries Prometheus for the candidate
   track and requires `error rate <= errorRateThreshold`,
   `p99 <= latencyP99ThresholdMs` and `requests >= minRequests`. A sample below
   `minRequests` is inconclusive: it neither passes nor fails, and the step keeps
   sampling until the analysis deadline.
2. **An observability failure is not a pass.** If Prometheus returns an error,
   times out, or returns more than one aggregate series, the release stays
   parked. When the analysis deadline expires without a conclusive passing
   sample, Gravity rolls back. There is no path from a failed query to a
   promotion.
3. **Promotion is observed, not assumed.** After the last step, the stable
   Deployment is updated to the new image. `Healthy` is written only when
   `readyReplicas >= replicas`, `updatedReplicas >= replicas` and the
   Deployment's `observedGeneration` matches its generation. Until then the phase
   stays `Progressing`, even if the old pods are still serving.
4. **Rollback is durable.** `failureLimit` consecutive breaching samples, an
   analysis timeout or an expired rollout budget calls the same rollback path:
   the canary or green Deployment is deleted, the stable Deployment is scaled
   back to the last good image, a blue/green Service selector is restored to
   `stable`, and the failed image is written to `status.lastFailedImage`. The
   same spec will not retry that image; a new image or a spec change starts a new
   release.

One deliberate exception: a canary step with `analysis: false` is a traffic
step, not a gate. The default final step at 100% has no analysis. Set
`analysis: true` on that step if the last traffic shift must be gated before the
stable Deployment is updated.

## Install

Gravity is distributed through the Go module, not a package registry. With Go
1.23 or newer:

```sh
go install github.com/Sifr-Dev/Gravity@latest
```

Go builds the module root, so the binary is named `Gravity`. The manager reads
the cluster from `-kubeconfig`, `KUBECONFIG` or the in-cluster configuration. It
needs the `GravityApp` CRD and the RBAC rules from the chart.

To install the full stack on a cluster, including the CRD, RBAC, operator
Deployment, metrics Service and optional monitoring:

```sh
helm install gravity ./charts/gravity --namespace gravity-system --create-namespace
```

The chart can also run a single-replica Prometheus and an OpenTelemetry
Collector for local evaluation.

Run one manager per cluster: either the `go install` binary with the CRD and
RBAC applied, or the chart's operator Deployment. Two managers reconciling the
same `GravityApp` objects will fight over the same Deployments.

**Release status.** `v0.2.0` is the current release. It includes the root
command, so both the tag and `@latest` install a runnable manager:

```sh
go install github.com/Sifr-Dev/Gravity@v0.2.0
```

The resulting binary is named `Gravity`, and `gravity-operator --version`
prints `v0.2.0` for the packaged and release builds.

## Quick start

The local flow builds the operator and the demo images, creates a kind cluster,
installs the chart with the bundled Prometheus, applies a load generator and
applies this `GravityApp`:

```sh
make images
./scripts/kind-up.sh
./scripts/deploy-local.sh
```

The manifest below is the one in
[`examples/sample-app/app.yaml`](examples/sample-app/app.yaml) and the one
`deploy-local.sh` applies:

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

Watch the rollout:

```sh
kubectl get gravityapps -w
```

Promote a healthy version, then roll out the faulty build:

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

`sample-app:3.0.0` is built with a 90% 5xx rate and 700 ms of added latency.
The canary analysis breaches both gates and Gravity returns the Service to
`sample-app:2.0.0`.

### What was run

The manifest above is the one applied by `deploy-local.sh` and used for every
transcript in [`evidence/`](evidence/). On 2025-01-06 this tree was built, loaded
into the existing kind v1.37.0 cluster and restarted as the operator Deployment.
The 2.0.0 promotion passed the 25% and 50% gates, then the faulty 3.0.0 rollout
breached both gates and rolled back to 2.0.0 at an error rate of 1.0000 and p99
of 995 ms. The full transcript is `evidence/demo.txt`. The earlier deployment and
rollback transcripts are `evidence/deploy.txt` and
`evidence/deploy-verified.txt`.

The kind cluster has one node. The operator ran as a single replica. The chart
used the bundled single-replica Prometheus, and the load generator ran in the
`default` namespace.

## How it works

A `GravityApp` becomes a stable Deployment and Service, plus a canary or green
Deployment while a release is in flight. Traffic is split by replica count
behind one Service, so weights are approximate. The operator owns both
Deployments and the Service, and writes status only from state it has observed.

```mermaid
flowchart LR
    user[Engineer] -->|kubectl apply GravityApp| api[Kubernetes API]
    api -->|watch| op[Gravity operator]
    op -->|create / update| stable[Deployment app-stable]
    op -->|create / update| candidate[Deployment app-canary or app-green]
    op -->|selector / replica ratio| svc[Service app]
    svc --> load[loadgen or users]
    stable -->|/metrics| prom[(Prometheus)]
    candidate -->|/metrics| prom
    op -->|PromQL: error rate, p99| prom
    op -->|status subresource| api
```

The full loop, state machine and rollback trigger are in
[`docs/architecture.md`](docs/architecture.md). The same documents in Arabic are
in [`docs/ar/`](docs/ar/).

## Verification

Run on this tree on 2025-01-06:

| Check | Command | Result |
|---|---|---|
| Build | `go build ./...` | pass |
| Vet | `go vet ./...` | pass |
| Unit tests | `go test ./... -count=1` | 4 packages with tests, 26 test functions, 32 cases |
| Race detector | `go test ./... -race -count=1` | pass |
| Format | `gofmt -l .` | no output |
| Chart assertions | `./scripts/check-chart.sh` | 6 default objects, 18 with every component |
| Chart unit tests | `helm unittest charts/gravity` | 4 suites, 17 tests |
| Terraform | `terraform -chdir=terraform fmt -check -recursive` and `terraform -chdir=terraform validate` | pass |
| Manifests | `python3 scripts/validate-manifests.py` | 8 YAML files, 9 dashboard panels, 4 alerts |
| Cluster demo | `./scripts/demo.sh` | 2.0.0 promoted; 3.0.0 rolled back at 1.0000 errors and 995 ms p99 |

The tests use the controller-runtime fake client. There is no envtest suite, so
admission, defaulting and the real Deployment controller are not exercised
in-process. The coverage, the cluster evidence and the checks that were not run
are listed in [`docs/verification.md`](docs/verification.md).

## Limits

- Canary weights are replica ratios behind one Service. They are approximate,
  and `replicas: 1` creates no canary.
- Prometheus is the only metrics source. A missing series reads as zero requests
  and stays inconclusive.
- The operator watches one cluster with cluster-wide RBAC. There is no
  namespace-scoped mode and no multi-cluster querying.
- The final canary step runs no analysis by default. Gate it explicitly if the
  last traffic shift must be tested.
- A rollback restores the desired state and deletes the candidate. It does not
  guarantee instant capacity while the stable pods restart.
- No admission webhook, PodDisruptionBudget, HPA, NetworkPolicy or image signing
  is created.

The complete list is in [`docs/limits.md`](docs/limits.md).

## Repository map

```text
main.go                       root command installed by `go install`
cmd/operator/                 container entrypoint, same manager
cmd/sample-app/               instrumented demo workload with fault injection
cmd/loadgen/                  fixed-rate HTTP load generator
api/v1alpha1/                 GravityApp types and deepcopy
internal/controller/          reconcile loop, canary and blue/green state machine, rollback
internal/operator/            manager construction shared by both entrypoints
internal/metrics/             Prometheus HTTP API client and query templates
internal/slo/                 pure SLO gate evaluation
internal/otlpexport/          OTLP/HTTP JSON span exporter
charts/gravity/               Helm chart: CRD, RBAC, operator, monitoring, OTel
observability/                Prometheus rules, Grafana dashboard, collector config
terraform/                    kind, namespace and Helm release module
examples/sample-app/          GravityApp and loadgen manifests
scripts/                      build, deploy, demo and verification scripts
evidence/                     cluster transcripts
docs/                         architecture, verification and limits
```

<p align="center"><picture><source media="(prefers-color-scheme: light)" srcset="assets/brand/lockup-horizontal-light.svg"><img src="assets/brand/lockup-horizontal-dark.svg" alt="Sifr" width="240"></picture><br><sub><a href="https://sifr.is-a.dev/p/gravity/">Gravity</a> · part of <a href="https://sifr.is-a.dev">Sifr</a> · <a href="assets/brand/README.md">Brand assets</a></sub></p>

## License

MIT. See [LICENSE](LICENSE).
