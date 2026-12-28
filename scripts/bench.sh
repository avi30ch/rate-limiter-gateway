#!/usr/bin/env bash
set -euo pipefail

GATEWAY_URL="${GATEWAY_URL:-http://localhost:8080}"
UPSTREAM_URL="${UPSTREAM_URL:-http://localhost:8081}"
CONTROL_URL="${CONTROL_URL:-http://localhost:8090}"
ADMIN_API_KEY="${ADMIN_API_KEY:-local-admin-key}"
DEMO_API_KEY="${DEMO_API_KEY:-demo-api-key}"
OUT_DIR="${OUT_DIR:-/tmp/rl-bench}"
mkdir -p "$OUT_DIR"

echo "Raising demo tenant limits so the load test measures gateway overhead, not 429s..."
TENANT_ID=$(curl -fsS "$CONTROL_URL/v1/tenants" -H "X-Admin-Key: $ADMIN_API_KEY" | python3 -c 'import json,sys; ts=json.load(sys.stdin)["data"]; print(next(t["id"] for t in ts if t["name"]=="demo"))')

curl -fsS -X PUT "$CONTROL_URL/v1/policies/$TENANT_ID" \
  -H "X-Admin-Key: $ADMIN_API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"algorithm":"token_bucket","limit":1000000,"window_seconds":60,"burst":1000000,"refill_rate":100000}' >/dev/null

# Give the gateway a moment to drop its policy cache after the pub/sub event.
sleep 1

echo
echo "== baseline: upstream directly (hey) =="
hey -n 8000 -c 40 -m GET "$UPSTREAM_URL/bench" | tee "$OUT_DIR/upstream-hey.txt"

echo
echo "== gateway path (hey) =="
hey -n 8000 -c 40 -m GET -H "X-API-Key: $DEMO_API_KEY" "$GATEWAY_URL/bench" | tee "$OUT_DIR/gateway-hey.txt"

if command -v k6 >/dev/null 2>&1; then
  echo
  echo "== baseline: upstream directly (k6) =="
  k6 run --summary-export "$OUT_DIR/upstream-k6.json" \
    -e VUS=40 -e DURATION=15s \
    -e UPSTREAM_URL="$UPSTREAM_URL" \
    scripts/k6-upstream.js

  echo
  echo "== gateway path (k6) =="
  k6 run --summary-export "$OUT_DIR/gateway-k6.json" \
    -e VUS=40 -e DURATION=15s \
    -e GATEWAY_URL="$GATEWAY_URL" \
    -e API_KEY="$DEMO_API_KEY" \
    scripts/loadtest.js
fi

echo
echo "Raw results written to $OUT_DIR"
