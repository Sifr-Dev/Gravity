#!/usr/bin/env bash
# Create (or reuse) the local kind cluster.
#
# Uses Docker when available, otherwise podman through kind's experimental
# provider. Override with KIND_EXPERIMENTAL_PROVIDER=podman|docker.
set -euo pipefail
cd "$(dirname "$0")/.."

CLUSTER=${CLUSTER:-gravity}
WAIT=${WAIT:-300s}

if [[ -z "${KIND_EXPERIMENTAL_PROVIDER:-}" ]]; then
  if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
    export KIND_EXPERIMENTAL_PROVIDER=docker
  elif command -v podman >/dev/null 2>&1; then
    export KIND_EXPERIMENTAL_PROVIDER=podman
  else
    echo "no working container runtime (docker or podman) found" >&2
    exit 1
  fi
fi

if kind get clusters | grep -qx "$CLUSTER"; then
  echo "==> cluster '$CLUSTER' already exists"
else
  echo "==> creating cluster '$CLUSTER' with provider $KIND_EXPERIMENTAL_PROVIDER"
  kind create cluster --name "$CLUSTER" --wait "$WAIT"
fi

kubectl cluster-info --context "kind-$CLUSTER"
kubectl get nodes -o wide
