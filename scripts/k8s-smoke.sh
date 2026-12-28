#!/usr/bin/env bash
set -euo pipefail

GATEWAY_URL="${GATEWAY_URL:-http://localhost:8080}"
CONTROL_URL="${CONTROL_URL:-http://localhost:8090}"
ADMIN_API_KEY="${ADMIN_API_KEY:-local-admin-key}"
DEMO_API_KEY="${DEMO_API_KEY:-demo-api-key}"

echo "waiting for gateway and control plane..."
for i in $(seq 1 60); do
  if curl -fsS "${GATEWAY_URL}/readyz" >/dev/null 2>&1 && curl -fsS "${CONTROL_URL}/readyz" >/dev/null 2>&1; then
    break
  fi
  if [[ "$i" -eq 60 ]]; then
    echo "timed out waiting for readiness" >&2
    exit 1
  fi
  sleep 2
done

echo "valid API key should pass"
body=$(curl -fsS "${GATEWAY_URL}/hello" -H "X-API-Key: ${DEMO_API_KEY}")
echo "$body"
echo "$body" | grep -q '"service":"echo"'

echo "lowering the demo tenant limit"
tenant_id=$(curl -fsS "${CONTROL_URL}/v1/tenants" -H "X-Admin-Key: ${ADMIN_API_KEY}" \
  | python3 -c 'import json,sys; print(next(t["id"] for t in json.load(sys.stdin)["data"] if t["name"]=="demo"))')

curl -fsS -X PUT "${CONTROL_URL}/v1/policies/${tenant_id}" \
  -H "X-Admin-Key: ${ADMIN_API_KEY}" \
  -H "Content-Type: application/json" \
  -d '{"algorithm":"token_bucket","limit":1,"window_seconds":60,"burst":1,"refill_rate":0.01}' >/dev/null

# Give the gateway a moment to drop its policy cache after pub/sub.
sleep 2

# Drain the single token, then the next request should be limited.
curl -sS -o /tmp/k8s-smoke-first.json -w "%{http_code}" "${GATEWAY_URL}/hello" -H "X-API-Key: ${DEMO_API_KEY}" >/tmp/k8s-smoke-first.code
echo
limited_code=$(curl -sS -o /tmp/k8s-smoke-429.json -w "%{http_code}" "${GATEWAY_URL}/hello" -H "X-API-Key: ${DEMO_API_KEY}")
echo "over-limit status: ${limited_code}"
cat /tmp/k8s-smoke-429.json
echo
if [[ "$limited_code" != "429" ]]; then
  echo "expected HTTP 429 after exceeding the tenant limit" >&2
  exit 1
fi

echo "kubernetes smoke test passed"
