# Evidence

The files here are captured command output, except this README.

| File | Produced by |
|---|---|
| `local-verify.txt` | `./scripts/verify.sh` (build, vet, tests, chart, Terraform, manifests) |
| `local-checks.txt` | an earlier `go test ./... -race` run, superseded by a clean run |
| `cluster-info.txt` | `kind create cluster` / `kubectl cluster-info` |
| `deploy.txt` | `./scripts/deploy-local.sh` |
| `demo.txt` | `./scripts/demo.sh` |
| `deploy-verified.txt` | `./scripts/build-images.sh`, `./scripts/deploy-local.sh` and `./scripts/demo.sh`: promotion, SLO breach and rollback |

The demo promotes `sample-app:2.0.0`, then rolls out `sample-app:3.0.0`,
which is built with a 90% 5xx rate and 700 ms of extra latency. Gravity's
canary analysis must observe the breach and roll back to `2.0.0`.

The cluster evidence was captured with kind v0.33.0 on
`kindest/node:v1.37.0`. The operator ran as a single replica.
