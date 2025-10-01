#!/usr/bin/env bash
# End-to-end demo: promote a healthy version, then roll out a deliberately
# faulty build and show Gravity rolling it back on an SLO breach.
#
# All output is real kubectl/Helm output; tee it into evidence/ when recording.
set -euo pipefail
cd "$(dirname "$0")/.."

APP=${APP:-sample}
NAMESPACE=${NAMESPACE:-default}
EVIDENCE=${EVIDENCE:-evidence}

mkdir -p "$EVIDENCE"

section() {
  echo
  echo "############################################################"
  echo "# $*"
  echo "############################################################"
}

section "1. baseline: stable version"
kubectl -n "$NAMESPACE" get gravityapp "$APP" -o wide
kubectl -n "$NAMESPACE" get deploy,svc,pods -l "gravity.sifr.dev/app=$APP"

section "2. promote sample-app:2.0.0 through the canary steps"
kubectl -n "$NAMESPACE" patch gravityapp "$APP" --type=merge -p '{"spec":{"image":"gravity/sample-app:2.0.0"}}'
kubectl -n "$NAMESPACE" wait --for=jsonpath='{.status.targetImage}'=gravity/sample-app:2.0.0 gravityapp/"$APP" --timeout=60s
kubectl -n "$NAMESPACE" get gravityapp "$APP" -o wide
kubectl -n "$NAMESPACE" wait --for=condition=Progressing=false gravityapp/"$APP" --timeout=300s
kubectl -n "$NAMESPACE" get gravityapp "$APP" -o jsonpath='{.status.phase}{"\n"}{.status.message}{"\n"}{.status.lastAnalysis.message}{"\n"}'
kubectl -n "$NAMESPACE" get gravityapp "$APP" -o wide

section "3. roll out the faulty build sample-app:3.0.0 (90% 5xx, 700ms)"
kubectl -n "$NAMESPACE" patch gravityapp "$APP" --type=merge -p '{"spec":{"image":"gravity/sample-app:3.0.0"}}'
kubectl -n "$NAMESPACE" wait --for=jsonpath='{.status.targetImage}'=gravity/sample-app:3.0.0 gravityapp/"$APP" --timeout=60s
kubectl -n "$NAMESPACE" get gravityapp "$APP" -o wide
kubectl -n "$NAMESPACE" get pods -l "gravity.sifr.dev/app=$APP" -o wide

section "4. wait for the SLO-gated rollback"
kubectl -n "$NAMESPACE" wait --for=condition=RolledBack=true gravityapp/"$APP" --timeout=300s || true
kubectl -n "$NAMESPACE" get gravityapp "$APP" -o yaml

section "5. after rollback: traffic is back on the stable image"
kubectl -n "$NAMESPACE" get deploy,svc,pods -l "gravity.sifr.dev/app=$APP"
kubectl -n "$NAMESPACE" get gravityapp "$APP" -o wide

section "6. release events"
kubectl -n "$NAMESPACE" get events --field-selector involvedObject.kind=GravityApp --sort-by=.lastTimestamp | tail -30

section "7. operator log"
kubectl -n gravity-system logs deploy/gravity --tail=40

section "8. Prometheus evidence for the breached canary"
echo "Peak canary error ratio and p99 during the failed release:"
kubectl -n gravity-system exec deploy/gravity-prometheus -- promtool query instant http://127.0.0.1:9090 \
  'max_over_time((sum(rate(gravity_http_requests_total{track="canary",code=~"5.."}[20s])) / clamp_min(sum(rate(gravity_http_requests_total{track="canary"}[20s])), 0.001))[10m:5s])'
kubectl -n gravity-system exec deploy/gravity-prometheus -- promtool query instant http://127.0.0.1:9090 \
  'max_over_time((histogram_quantile(0.99, sum by (le) (rate(gravity_http_request_duration_seconds_bucket{track="canary"}[20s]))))[10m:5s])'
echo "Peak stable error ratio over the same window (should stay near zero):"
kubectl -n gravity-system exec deploy/gravity-prometheus -- promtool query instant http://127.0.0.1:9090 \
  'max_over_time((sum(rate(gravity_http_requests_total{track="stable",code=~"5.."}[20s])) / clamp_min(sum(rate(gravity_http_requests_total{track="stable"}[20s])), 0.001))[10m:5s])'

