# Evidence

Everything in this directory comes from a command run on this machine. The
cluster transcripts are verbatim `tee` output; `environment-blocker.txt` is a
transcript of the commands and errors that prevent re-running them today, and
`README.md` is the only hand-written file.

| File | Produced by |
|---|---|
| `local-verify.txt` | `./scripts/verify.sh` (build, vet, tests, chart, Terraform, manifests) |
| `local-checks.txt` | `go test ./... -race` attempt that hit a full `/tmp` (superseded by a clean run) |
| `cluster-info.txt` | `kind create cluster` / `kubectl cluster-info` |
| `deploy.txt` | `./scripts/deploy-local.sh` |
| `demo.txt` | `./scripts/demo.sh` |
| `environment-blocker.txt` | historical kernel/module mismatch, resolved by the 2026-11-29 reboot |
| `deploy-verified.txt` | `./scripts/build-images.sh`, `./scripts/deploy-local.sh` and `./scripts/demo.sh` on 2026-11-29 after the upgrade: real promotion, SLO breach and rollback |

The demo promotes `sample-app:2.0.0`, then rolls out `sample-app:3.0.0`,
which is built with a 90% 5xx rate and 700 ms of extra latency. Gravity's
canary analysis must observe the breach and roll back to `2.0.0`.

## Deployment status

The cluster evidence was captured on 2026-11-28 with kind v0.33.0 on
`kindest/node:v1.37.0`. On 2026-11-29 the host boots a kernel whose modules
are not installed (`7.3.4-zen2-2-zen` vs `/lib/modules/7.3.6-zen1-1-zen`), so
`tun`/`veth`/`bridge` cannot be loaded and no container network namespace can
be created. Re-verification was completed on 2026-11-29 after rebooting into the
installed kernel; see `deploy-verified.txt`. The old blocker transcript is
kept as history in `environment-blocker.txt`.
