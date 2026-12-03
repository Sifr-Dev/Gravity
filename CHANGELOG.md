# Changelog

All notable changes to Gravity are recorded here. The project uses semantic
versioning and the format follows Keep a Changelog.

## v0.2.0 - 2026-12-03

### Added

- Root `Gravity` command, so `go install github.com/Sifr-Dev/Gravity@latest`
  builds a runnable controller manager. `cmd/operator` builds the same manager
  for the container image.
- `docs/architecture.md`, `docs/verification.md` and `docs/limits.md`.
- `CHANGELOG.md`.
- GitHub Actions release workflow: on a `v*` tag it runs the tests, builds the
  manager for linux/amd64 and linux/arm64 into `tar.gz` archives with
  `SHA256SUMS`, and attaches them to the GitHub Release.
- `--version` on the manager. The release build stamps it with
  `-ldflags "-X ...internal/operator.Version=<tag>"`, and the default reports
  the current release.
- Distribution-native packaging under `packaging/` for Debian, Fedora, openSUSE,
  Gentoo and Nix. Every channel builds the same `cmd/operator` source from the
  `v0.2.0` tag tarball and installs `/usr/bin/gravity-operator`.
- Sifr v7 product mark at `assets/brand/product.svg` and the horizontal lockups
  in `assets/brand/`.

### Changed

- README is organised around the safety guarantee, the `go install` path, a
  real `GravityApp` quick start and the current verification results.
- Arabic README follows the same structure in technical Arabic.
- `evidence/` keeps the cluster transcripts and drops the stale local tool run
  logs.

### Removed

- The committed `sample-app` build artefact at the repository root.

## v0.1.0 - 2026-12-01

Initial release.

### Added

- `GravityApp` CRD (`gravity.sifr.dev/v1alpha1`) with canary and blue/green
  strategies, SLO gates, rollback policy and a status subresource.
- Controller that creates stable, canary and green Deployments and Services,
  evaluates Prometheus error-rate and p99-latency gates, and rolls back on a
  breach, an analysis timeout or an expired rollout budget.
- Fail-closed handling for Prometheus outages, `failureLimit` consecutive
  breaches, `minRequests` inconclusive samples, revision history and the
  `lastFailedImage` hold.
- Helm chart with CRD, RBAC, operator Deployment, metrics Service, optional
  ServiceMonitor, PodMonitor and PrometheusRule, a single-replica local
  Prometheus and an OpenTelemetry Collector.
- Terraform module for a kind cluster, namespace, image loading and the Helm
  release.
- Prometheus recording rules and four alerts, a nine-panel Grafana dashboard and
  an OTel Collector configuration.
- Instrumented sample HTTP application with a fault-injection endpoint and a
  fixed-rate load generator.
- Cluster evidence for a canary promotion and a real SLO-gated rollback.
