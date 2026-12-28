#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CLUSTER_NAME="${KIND_CLUSTER_NAME:-rate-limiter}"
KIND_CONFIG="${ROOT}/k8s/kind-config.yaml"

need() {
  command -v "$1" >/dev/null 2>&1 || {
    echo "missing required tool: $1" >&2
    exit 1
  }
}

need docker
need kind
need kubectl

if ! kind get clusters | grep -qx "$CLUSTER_NAME"; then
  echo "creating kind cluster ${CLUSTER_NAME}..."
  kind create cluster --name "$CLUSTER_NAME" --config "$KIND_CONFIG"
else
  echo "kind cluster ${CLUSTER_NAME} already exists"
fi

echo "building images..."
docker build -t rate-limiter/gateway:local "${ROOT}/gateway"
docker build -t rate-limiter/control-plane:local "${ROOT}/control-plane"
docker build -t rate-limiter/echo:local "${ROOT}/echo"

echo "loading images into kind..."
kind load docker-image --name "$CLUSTER_NAME" \
  rate-limiter/gateway:local \
  rate-limiter/control-plane:local \
  rate-limiter/echo:local

echo "applying manifests..."
kubectl apply -k "${ROOT}/k8s/overlays/local"

echo "waiting for rollouts..."
kubectl -n rate-limiter rollout status deploy/redis --timeout=180s
kubectl -n rate-limiter rollout status deploy/postgres --timeout=180s
kubectl -n rate-limiter rollout status deploy/echo --timeout=180s
kubectl -n rate-limiter rollout status deploy/control-plane --timeout=180s
kubectl -n rate-limiter rollout status deploy/gateway --timeout=180s

echo
echo "stack is up"
echo "  gateway:        http://localhost:8080"
echo "  control plane:  http://localhost:8090"
echo "run ./scripts/k8s-smoke.sh to exercise the gateway"
