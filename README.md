# Distributed Rate Limiter & API Gateway

A small production-style stack for putting per-tenant rate limits in front of HTTP services.

- **Go gateway (data plane)** authenticates API keys, applies Redis-backed limits, and reverse-proxies to a tenant upstream.
- **Node.js + TypeScript control plane** is a versioned **REST API** for tenants, API keys, policies, and live usage.
- **Redis** stores limiter state, hashed keys, and policy cache entries, and fans out policy changes over pub/sub.
- **Postgres** is the source of truth for control-plane config.

The stack runs on Kubernetes. Docker Compose is still available as a quick local option.

## Architecture

```mermaid
flowchart LR
  Client -->|API key| Gateway[Go gateway]
  Admin -->|X-Admin-Key| Control[Control plane REST API]
  Control -->|SQL| Postgres[(Postgres)]
  Control -->|keys, policies, pub/sub| Redis[(Redis)]
  Gateway -->|Lua rate limit + key lookup| Redis
  Gateway -->|HTTP| Upstream[Echo / tenant upstream]
```

Request path:

1. Client sends `X-API-Key` or `Authorization: Bearer <key>`.
2. Gateway hashes the key with SHA-256 and looks up the tenant in Redis.
3. Gateway loads the tenant policy (in-process cache, invalidated by Redis pub/sub).
4. A Lua script atomically applies either token bucket or sliding-window limiting.
5. Allowed requests are proxied to the tenant upstream. Limited requests get `429` plus `Retry-After` and `X-RateLimit-*`.

The control plane never sits on the request path. It writes Postgres, hydrates Redis, and publishes `rl:policy-updates` so gateways drop stale cache entries without a restart.

## Rate limiting algorithms

Both algorithms run as Redis Lua scripts and use `TIME` from Redis so multiple gateway replicas share one clock.

### Token bucket

Each tenant has a bucket with capacity `burst` and refill rate `refill_rate` tokens per second. A request costs one token. Idle tenants accumulate tokens up to the burst. This is a good default for APIs that can tolerate short spikes.

Trade-offs: cheap (one hash per tenant), allows bursts, and `Retry-After` is just the time to earn another token. It does not enforce a hard cap inside a calendar window.

### Sliding-window counter

The limiter keeps counts for the current and previous fixed windows and estimates usage as:

```
previous * (1 - elapsed/window) + current
```

This is smoother than a fixed window and much cheaper than storing a log of every request timestamp.

Trade-offs: approximate at window boundaries, two keys per tenant, and `Retry-After` is the time until the current window rolls. A sliding-window log is more accurate, but memory grows with the request rate.

Policies are selected per tenant through the REST API (`algorithm`: `token_bucket` or `sliding_window`).

## Run on Kubernetes

Requirements: Docker, [kind](https://kind.sigs.k8s.io/), and `kubectl`.

```bash
make kind-up
make kind-smoke
```

`make kind-up` creates a kind cluster, builds the gateway, control plane, and echo images, loads them into the cluster, applies `k8s/overlays/local`, and waits for rollouts. The kind config uses nftables kube-proxy so ClusterIP routing works on kernels that omit the `xt_statistic` iptables match. The local overlay publishes:

| Service | URL |
| --- | --- |
| Gateway | http://localhost:8080 |
| Control plane REST API | http://localhost:8090 |

Manifests live under `k8s/`:

- `k8s/base` — Namespace, Deployments, Services, ConfigMap, Secret, probes, resource requests/limits, and a gateway HorizontalPodAutoscaler
- `k8s/overlays/local` — kind-friendly NodePorts and local image tags

```bash
kubectl apply -k k8s/overlays/local
```

Postgres is included because the control plane stores tenants, hashed API keys, and policies there. Redis still holds limiter state and policy pub/sub.

The gateway HPA scales on CPU between 2 and 6 replicas. kind does not ship metrics-server, so the HPA object is created even if scaling stays idle until metrics are installed.

Tear the cluster down with `make kind-down`.

## Run locally with Docker Compose

Requirements: Docker Compose.

```bash
docker compose up --build
```

Demo defaults (local only):

| Service | URL |
| --- | --- |
| Gateway | http://localhost:8080 |
| Control plane REST API | http://localhost:8090 |
| OpenAPI spec | http://localhost:8090/openapi.yaml |
| REST docs page | http://localhost:8090/docs |
| Echo upstream | http://localhost:8081 |

```bash
# proxied request
curl -i http://localhost:8080/hello -H "X-API-Key: demo-api-key"

# list tenants
curl http://localhost:8090/v1/tenants -H "X-Admin-Key: local-admin-key"
```

Override the demo credentials with `ADMIN_API_KEY` and `DEMO_API_KEY`. Do not reuse these values outside local compose.

Useful Make targets:

```bash
make up        # docker compose up --build -d
make down
make kind-up   # kind cluster + kubectl apply -k k8s/overlays/local
make kind-smoke
make kind-down
make test
make lint
make demo
make bench
```

## Control plane REST API

The control plane is a resource-oriented REST API under `/v1`. Successful responses wrap payloads in `data`. List endpoints are paginated with `limit` (1-100, default 20) and an opaque `cursor`. Errors always look like:

```json
{
  "error": {
    "code": "not_found",
    "message": "tenant not found"
  }
}
```

Auth: `X-Admin-Key: <admin key>` or `Authorization: Bearer <admin key>`.

The OpenAPI document is checked in at [`control-plane/openapi.yaml`](control-plane/openapi.yaml) and served at `GET /openapi.yaml`.

### Tenants

```bash
# create
curl -i http://localhost:8090/v1/tenants \
  -H "X-Admin-Key: local-admin-key" \
  -H "Content-Type: application/json" \
  -d '{"name":"acme","upstream_url":"http://echo:8081"}'

# list
curl "http://localhost:8090/v1/tenants?limit=20" \
  -H "X-Admin-Key: local-admin-key"

# get / patch / delete
curl http://localhost:8090/v1/tenants/$TENANT_ID -H "X-Admin-Key: local-admin-key"
curl -X PATCH http://localhost:8090/v1/tenants/$TENANT_ID \
  -H "X-Admin-Key: local-admin-key" \
  -H "Content-Type: application/json" \
  -d '{"enabled":false}'
curl -X DELETE http://localhost:8090/v1/tenants/$TENANT_ID \
  -H "X-Admin-Key: local-admin-key"
```

`POST /v1/tenants` returns `201` and a `Location` header. Create also inserts a default token-bucket policy.

### API keys

Plaintext secrets are returned only on create or rotate. Postgres stores a SHA-256 hash.

```bash
# create
curl -i http://localhost:8090/v1/tenants/$TENANT_ID/api-keys \
  -H "X-Admin-Key: local-admin-key" \
  -H "Content-Type: application/json" \
  -d '{"name":"primary"}'

# list / get
curl http://localhost:8090/v1/tenants/$TENANT_ID/api-keys \
  -H "X-Admin-Key: local-admin-key"
curl http://localhost:8090/v1/tenants/$TENANT_ID/api-keys/$KEY_ID \
  -H "X-Admin-Key: local-admin-key"

# rotate (revokes the old key, returns a new secret once)
curl -X POST http://localhost:8090/v1/tenants/$TENANT_ID/api-keys/$KEY_ID/rotate \
  -H "X-Admin-Key: local-admin-key"

# revoke
curl -X DELETE http://localhost:8090/v1/tenants/$TENANT_ID/api-keys/$KEY_ID \
  -H "X-Admin-Key: local-admin-key"
```

### Policies

```bash
curl http://localhost:8090/v1/policies -H "X-Admin-Key: local-admin-key"

curl -X PUT http://localhost:8090/v1/policies/$TENANT_ID \
  -H "X-Admin-Key: local-admin-key" \
  -H "Content-Type: application/json" \
  -d '{
    "algorithm":"sliding_window",
    "limit":100,
    "window_seconds":60,
    "burst":100,
    "refill_rate":2
  }'
```

A policy update is written to Postgres, copied into Redis, and published on `rl:policy-updates`.

### Live usage

```bash
curl http://localhost:8090/v1/tenants/$TENANT_ID/metrics \
  -H "X-Admin-Key: local-admin-key"
```

## Gateway endpoints

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/healthz` | Liveness |
| `GET` | `/readyz` | Redis readiness |
| `GET` | `/metrics` | Prometheus metrics |
| `*` | any other path | Authenticated reverse proxy |

Limited responses:

```http
HTTP/1.1 429 Too Many Requests
Retry-After: 1
X-RateLimit-Limit: 20
X-RateLimit-Remaining: 0
X-RateLimit-Reset: 1710000000
```

## Tests

Gateway tests need Redis on `localhost:6379`. Control-plane tests need Postgres and Redis.

```bash
# with compose dependencies already running
cd gateway && REDIS_ADDR=localhost:6379 go test ./... -race
cd control-plane && DATABASE_URL=postgres://ratelimit:ratelimit@127.0.0.1:5432/ratelimit_test npm test
```

GitHub Actions runs lint and tests for both services, a compose smoke test, and a kind deploy that checks a valid API key and an over-limit `429`.

## Benchmarks

Measured on this machine with the compose stack, 40 concurrent clients, after raising the demo tenant limit so the run measured gateway overhead rather than `429`s.

`hey -n 8000 -c 40`:

| Path | Throughput | p50 | p99 |
| --- | --- | --- | --- |
| Echo upstream directly | 2521 req/s | 8.6 ms | 79.9 ms |
| Through the gateway | 619 req/s | 55.1 ms | 198.0 ms |
| Added latency |  | 46.5 ms | 118.1 ms |

k6, 40 VUs for 15s:

| Path | Throughput | p50 | p95 |
| --- | --- | --- | --- |
| Echo upstream directly | 2048 req/s | 9.68 ms | 71.86 ms |
| Through the gateway | 481 req/s | 72.73 ms | 180.71 ms |

All recorded requests returned HTTP 200. Reproduce with `make bench` once the stack is up (`hey` and optionally `k6` on `PATH`).

These numbers include Docker Desktop-style localhost hops, JSON access logs, Redis Lua, and the echo upstream. They are a local baseline, not a production capacity claim.

## Layout

```
gateway/          Go reverse proxy and Redis limiters
control-plane/    TypeScript REST API, OpenAPI spec, SQL migrations
echo/             Sample upstream
scripts/          Demo, load-test, and kind helpers
k8s/              Kustomize manifests for Kubernetes
docker-compose.yml
```
