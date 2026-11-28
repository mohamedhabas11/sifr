#!/usr/bin/env bash
# Sifr: kind e2e smoke suite.
# Deploys the dev stack (Keycloak + Postgres + MinIO + app) and runs smoke checks.
# Full create→retrieve→consume e2e lands with Phase M3 (OIDC handler wiring).
set -euo pipefail
cd "$(dirname "$0")/.."

CLUSTER="${1:-sifr}"
NAMESPACE="sifr"

echo "== waiting for keycloak"
kubectl -n "$NAMESPACE" wait --for=condition=available deployment/keycloak --timeout=420s || {
  kubectl -n "$NAMESPACE" logs deploy/keycloak | tail -40; exit 1; }

echo "== waiting for app"
kubectl -n "$NAMESPACE" wait --for=condition=available deployment/app --timeout=240s || {
  kubectl -n "$NAMESPACE" logs deploy/app | tail -40; exit 1; }

echo "== healthz"
kubectl -n "$NAMESPACE" exec deploy/app -- wget -qO- http://localhost:8080/healthz && echo " app-healthz-ok"

echo "== postgres ready"
kubectl -n "$NAMESPACE" exec deploy/app -- sh -c 'nc -z postgres 5432' 2>/dev/null && echo " postgres-ok" || \
  kubectl -n "$NAMESPACE" exec statefulset/postgres -- pg_isready -U sifr -d sifr

echo "== minio ready"
kubectl -n "$NAMESPACE" exec deploy/minio -- mc ready local /data && echo " minio-ok"

echo "== keycloak realm ok"
kubectl -n "$NAMESPACE" exec deploy/keycloak -- kc-health --server http://localhost:8080 --short

echo "e2e-kind smoke suite passed."
