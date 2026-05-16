# Verification

This page records what is tested, how it is tested, and what is not covered.
Commands were run on 2025-01-06 with Go 1.27.4 on linux/amd64, Helm 4.3.0,
Terraform 1.15.9 and Python 3.14.

## Unit tests

```sh
go build ./...
go vet ./...
go test ./... -count=1
go test ./... -race -count=1
gofmt -l .
```

All five commands pass. `gofmt -l` prints nothing. The race detector reports no
data races. `go test ./...` runs four packages with tests:

| Package | Test functions | Cases | What is covered |
|---|---|---|---|
| `internal/controller` | 18 | 18 | initial deployment, invalid spec, canary promotion, canary rollback, inconclusive traffic timeout, Prometheus outage, blue/green cutover and rollback, deletion, rollout deadline with unready pods, rollback disabled, superseded release, history limit, blue/green budget, deletion during release, defaults, deployment drift, replica split |
| `internal/metrics` | 5 | 5 | Prometheus response parsing, empty result, upstream errors, custom query templates, invalid template |
| `internal/otlpexport` | 2 | 2 | OTLP/HTTP JSON export and collector errors |
| `internal/slo` | 1 | 7 | table test with six observations: healthy, error breach, latency breach, both breaches, exactly at threshold, insufficient traffic |
| **Total** | **26** | **32** | |

The controller tests use `sigs.k8s.io/controller-runtime/pkg/client/fake`. The
harness advances a fake clock, injects SLO samples through a `metrics.Source`
stub, and writes Deployment status by hand. The tests therefore assert the
controller's decisions, not the API server's or the Deployment controller's
behaviour.

## What envtest does not cover

There is no envtest suite. No `setup-envtest` binaries are downloaded and the
tests do not start a kube-apiserver or etcd. As a result, the following are not
exercised in-process:

- CRD schema validation, defaulting markers and the `status` subresource.
- Admission, because Gravity has no webhook.
- The real Deployment controller that sets `readyReplicas`, `updatedReplicas`
  and `observedGeneration`.
- Service endpoint programming and kube-proxy distribution.
- Finalizer removal during a real deletion, including garbage collection of
  owned objects.

The chart tests and the recorded kind runs cover parts of this boundary, but
they are not a substitute for envtest or an e2e suite.

## Chart, Terraform and manifests

```sh
helm lint charts/gravity
helm template gravity charts/gravity --include-crds
./scripts/check-chart.sh
helm unittest charts/gravity
terraform -chdir=terraform fmt -check -recursive
terraform -chdir=terraform init -backend=false
terraform -chdir=terraform validate
python3 scripts/validate-manifests.py
```

Results on this tree:

| Check | Result |
|---|---|
| `helm lint` | 1 chart linted, 0 failed. The only message is that an icon is recommended. |
| `helm template` defaults | 6 objects, including the CRD |
| `helm template` with every optional component | 18 objects |
| `./scripts/check-chart.sh` | passed, with assertions on the CRD, RBAC, Deployment, probes, monitors, alerts, OTel ConfigMap and Prometheus rule mount |
| `helm unittest charts/gravity` | 4 suites, 17 tests passed |
| `terraform fmt -check -recursive` | pass |
| `terraform init -backend=false` and `terraform validate` | pass |
| `python3 scripts/validate-manifests.py` | 8 YAML files, a 9-panel dashboard, 4 alerts, collector config |

`promtool` is not installed on this machine, so `promtool check rules` was not
run here. The CI workflow runs it in a `prom/prometheus:v2.55.1` container.

## Installation path

The module path is `github.com/Sifr-Dev/Gravity`. The root package is now
`package main`, so a local `go install .` produces a binary named `Gravity`, and
the arguments are the manager flags plus the standard controller-runtime and
zap flags:

```text
Usage of .../Gravity:
  -health-probe-bind-address string
  -kubeconfig string
  -leader-elect
  -metrics-bind-address string
  -prometheus-timeout duration
  -zap-devel
  -zap-encoder value
  -zap-log-level value
  -zap-stacktrace-level value
  -zap-time-encoding value
```

The published `v0.1.0` tag predates the root package. `go install
github.com/Sifr-Dev/Gravity@latest` downloads `v0.1.0` and fails with:

```text
module github.com/Sifr-Dev/Gravity@latest found (v0.1.0), but does not contain package github.com/Sifr-Dev/Gravity
```

The same manager is installable from the tagged subpackage, which is in
`v0.1.0`:

```sh
go install github.com/Sifr-Dev/Gravity/cmd/operator@v0.1.0
```

That produces a binary named `operator`. The root command resolves from the next
tag. This page records the state of the published tag, not a claim that the next
tag exists.

## Cluster evidence

The files in [`evidence/`](../evidence/) are captured terminal output from a
kind cluster. The cluster was created with kind v0.33.0 and
`kindest/node:v1.37.0`. It has one node, and the operator ran as a single
replica in `gravity-system`.

| Transcript | Date | Run |
|---|---|---|
| `cluster-info.txt` | 2025-01-06 | kind cluster, node, operator Deployment, metrics Service and CRD |
| `deploy.txt` | 2025-01-06 | image loading, chart install, sample `GravityApp` apply, first rollout |
| `deploy-verified.txt` | 2025-01-06 | a second image build and deployment, promotion and rollback |
| `demo.txt` | 2025-01-06 | current tree: 1.0.0 to 2.0.0 promotion, faulty 3.0.0 rollout, rollback, events, operator log and Prometheus queries |

The 2025-01-06 run used this tree. `./scripts/build-images.sh` built the
operator, sample app and load generator images, `./scripts/deploy-local.sh`
loaded them into the existing kind cluster and applied the chart and the sample
`GravityApp`, and the operator Deployment was restarted so the new binary ran.
The measured values were:

- `demo.txt`, 2025-01-06: peak canary error rate 1.0000, p99 995 ms, rollback
  to `gravity/sample-app:2.0.0`.
- `deploy-verified.txt`, 2025-01-06: peak canary error rate 0.8736, p99 995 ms,
  rollback to `gravity/sample-app:2.0.0`.

The run reused the existing kind cluster. It did not create the cluster from
scratch.

## Not verified here

- GitHub Actions results. `.github/workflows/ci.yml` defines the Go, Helm,
  Terraform and manifest jobs, but no workflow run is part of this revision.
- Creating the kind cluster from scratch. The 2025-01-06 run reused the existing
  `gravity` cluster.
- envtest, admission and real Deployment controller behaviour.
- Multi-replica leader election. The flag exists; every recorded run used one
  replica.
- Production Prometheus, Thanos, Cortex or remote read.
- Image signing, SBOM generation and policy enforcement.
- PodDisruptionBudget, HPA and NetworkPolicy behaviour, because Gravity creates
  none.
- OTel metrics and logs pipelines from the workload. The sample app exports
  traces; the collector configuration includes metrics and logs pipelines, but
  the demo does not push application metrics or logs through them.

## Related

- [Architecture](architecture.md)
- [Limits](limits.md)
