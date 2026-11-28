#!/usr/bin/env bash
# Sifr: kind dev stack lifecycle.
# Usage: scripts/kind-up.sh [cluster-name]
set -euo pipefail

CLUSTER="${1:-sifr}"
cd "$(dirname "$0")/.."

kind delete cluster "$CLUSTER" >/dev/null 2>&1 || true
kind create cluster --name "$CLUSTER"

docker build -f Dockerfile.backend -t sifr-backend:dev .

kubectl apply -f k8s/kind.yaml 2>/dev/null || true
kubectl apply -f k8s/postgres.yaml
kubectl apply -f k8s/minio.yaml
kubectl apply -f k8s/keycloak.yaml
kubectl apply -f k8s/app.yaml

kubectl -n sifr rollout status deploy/app --timeout=180s
kubectl -n sifr rollout status deploy/keycloak --timeout=300s
kubectl -n sifr rollout status statefulset/postgres --timeout=180s
kubectl -n sifr rollout status deploy/minio --timeout=180s

echo "kind cluster '$CLUSTER' is up (app, keycloak, postgres, minio)."
