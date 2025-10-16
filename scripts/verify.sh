#!/usr/bin/env bash
# Run every verification that does not require a live cluster.
set -uo pipefail
cd "$(dirname "$0")/.."

status=0
run() {
  echo
  echo "============================================================"
  echo "==> $*"
  echo "============================================================"
  if ! "$@"; then
    echo "FAILED: $*" >&2
    status=1
  fi
}

run go build ./...
run go vet ./...
run go test ./... -count=1
run gofmt -l .

if command -v helm >/dev/null 2>&1; then
  run helm lint charts/gravity
  run ./scripts/check-chart.sh
else
  echo "helm not found; skipping chart checks"
  status=1
fi

if command -v terraform >/dev/null 2>&1; then
  run terraform -chdir=terraform fmt -check -recursive
  if [[ -f terraform/.terraform.lock.hcl ]]; then
    run terraform -chdir=terraform validate
  else
    echo "terraform init has not completed; run 'terraform -chdir=terraform init -backend=false'"
    status=1
  fi
else
  echo "terraform not found; skipping terraform checks"
  status=1
fi

run python3 scripts/validate-manifests.py

if command -v promtool >/dev/null 2>&1; then
  run promtool check rules observability/prometheus/rules.yaml
elif command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1 \
  && docker image inspect prom/prometheus:v2.55.1 >/dev/null 2>&1; then
  run docker run --rm --entrypoint promtool -v "$PWD/observability/prometheus:/rules:ro" \
    prom/prometheus:v2.55.1 check rules /rules/rules.yaml
else
  echo "promtool unavailable; skipping Prometheus rule syntax check"
fi

echo
if [[ $status -eq 0 ]]; then
  echo "all checks passed"
else
  echo "one or more checks failed" >&2
fi
exit $status
