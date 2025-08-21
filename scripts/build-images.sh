#!/usr/bin/env bash
# Build the operator, sample workload and load generator, then package them as
# tiny scratch images. No base image is pulled.
set -euo pipefail
cd "$(dirname "$0")/.."

RUNTIME=${RUNTIME:-docker}
if ! command -v "$RUNTIME" >/dev/null 2>&1; then
  echo "container runtime '$RUNTIME' not found" >&2
  exit 1
fi
if ! "$RUNTIME" info >/dev/null 2>&1; then
  echo "container runtime '$RUNTIME' is not running" >&2
  exit 1
fi

mkdir -p bin
export CGO_ENABLED=0 GOOS=linux GOARCH=amd64

echo "==> building static binaries"
go build -trimpath -ldflags "-s -w" -o bin/gravity-operator ./cmd/operator
go build -trimpath -ldflags "-s -w" -o bin/loadgen ./cmd/loadgen
go build -trimpath -ldflags "-s -w" -o bin/sample-app ./cmd/sample-app

echo "==> building images"
"$RUNTIME" build -q -f deploy/docker/Dockerfile.operator -t gravity/operator:0.1.0 .
"$RUNTIME" build -q -f deploy/docker/Dockerfile.loadgen -t gravity/loadgen:0.1.0 .
"$RUNTIME" build -q -f deploy/docker/Dockerfile.sample-app -t gravity/sample-app:1.0.0 .
"$RUNTIME" build -q -f deploy/docker/Dockerfile.sample-app -t gravity/sample-app:2.0.0 .

# A deliberately faulty build: 90% 5xx and 700ms latency by default. This is
# the image the rollback demo rolls out.
echo "==> building faulty sample-app:3.0.0"
go build -trimpath \
  -ldflags "-s -w -X main.buildDefaultErrorRate=0.9 -X main.buildDefaultLatencyMs=700" \
  -o bin/sample-app ./cmd/sample-app
"$RUNTIME" build -q -f deploy/docker/Dockerfile.sample-app -t gravity/sample-app:3.0.0 .

echo "==> restoring the healthy sample-app binary"
go build -trimpath -ldflags "-s -w" -o bin/sample-app ./cmd/sample-app

"$RUNTIME" images --format '{{.Repository}}:{{.Tag}} {{.Size}}' | grep '^gravity/' || true
