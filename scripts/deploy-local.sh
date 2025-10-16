#!/usr/bin/env bash
# Install the operator and the bundled local Prometheus on the current
# kubeconfig, load the demo images and apply the sample workload.
set -euo pipefail
cd "$(dirname "$0")/.."

CLUSTER=${CLUSTER:-gravity}
RELEASE=${RELEASE:-gravity}
NAMESPACE=${NAMESPACE:-gravity-system}
IMAGE_TAG=${IMAGE_TAG:-0.1.0}
OTEL_ENABLED=${OTEL_ENABLED:-false}

echo "==> loading images into kind cluster '$CLUSTER'"
for image in gravity/operator:"$IMAGE_TAG" gravity/sample-app:1.0.0 gravity/sample-app:2.0.0 gravity/sample-app:3.0.0 gravity/loadgen:0.1.0; do
  kind load docker-image "$image" --name "$CLUSTER"
done

echo "==> installing chart"
helm upgrade --install "$RELEASE" charts/gravity \
  --namespace "$NAMESPACE" \
  --create-namespace \
  --set image.repository=gravity/operator \
  --set image.tag="$IMAGE_TAG" \
  --set image.pullPolicy=IfNotPresent \
  --set monitoring.localPrometheus.enabled=true \
  --set otel.enabled="$OTEL_ENABLED" \
  --wait --timeout 5m

echo "==> deploying demo workload"
kubectl apply -f examples/sample-app/loadgen.yaml
kubectl apply -f examples/sample-app/app.yaml

kubectl -n default wait --for=condition=Available gravityapp/sample --timeout=180s
kubectl get gravityapps -o wide
