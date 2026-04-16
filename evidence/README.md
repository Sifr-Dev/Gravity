# Evidence

These files are captured terminal output from a kind cluster. Local unit, chart,
Terraform and manifest checks are recorded in
[`docs/verification.md`](../docs/verification.md).

| File | Date | Produced by |
|---|---|---|
| `cluster-info.txt` | 2025-01-06 | `kind create cluster`, `kubectl cluster-info`, `kubectl get nodes`, the operator Deployment, the metrics Service and the CRD |
| `deploy.txt` | 2025-01-06 | `./scripts/build-images.sh` and `./scripts/deploy-local.sh`: image loading, chart install, sample `GravityApp` apply and first rollout |
| `deploy-verified.txt` | 2025-01-06 | a second image build and deployment on the same cluster, followed by the promotion and rollback |
| `demo.txt` | 2025-01-06 | `./scripts/build-images.sh`, `./scripts/deploy-local.sh` and `./scripts/demo.sh` on the current tree: 1.0.0 to 2.0.0 promotion, faulty 3.0.0 rollout, rollback, events, operator log and Prometheus queries |

The cluster was created with kind v0.33.0 and `kindest/node:v1.37.0`. It has one
node. The operator ran as a single replica in `gravity-system`, and the chart
used the bundled single-replica Prometheus. The demo promotes
`sample-app:2.0.0`, then rolls out `sample-app:3.0.0`, which is built with a 90%
5xx rate and 700 ms of added latency. Gravity rolls it back to `2.0.0`.
