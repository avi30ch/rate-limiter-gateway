package server_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/avi30ch/rate-limiter-gateway/gateway/internal/auth"
	"github.com/avi30ch/rate-limiter-gateway/gateway/internal/metrics"
	"github.com/avi30ch/rate-limiter-gateway/gateway/internal/policy"
	"github.com/avi30ch/rate-limiter-gateway/gateway/internal/proxy"
	"github.com/avi30ch/rate-limiter-gateway/gateway/internal/ratelimit"
	"github.com/avi30ch/rate-limiter-gateway/gateway/internal/server"
	"github.com/redis/go-redis/v9"
)

func TestGatewayAuthRateLimitAndProxy(t *testing.T) {
	rdb := redisClient(t)
	ctx := context.Background()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "" {
			t.Errorf("gateway should strip X-API-Key before forwarding")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	rawKey := "integration-test-key"
	hash := auth.HashKey(rawKey)
	tenantID := "tenant-int-1"

	mustSetJSON(t, rdb, "rl:apikey:"+hash, policy.APIKeyRecord{
		TenantID: tenantID,
		KeyID:    "key-1",
		Status:   "active",
	})
	mustSetJSON(t, rdb, "rl:tenant:"+tenantID+":policy", policy.TenantPolicy{
		TenantID:      tenantID,
		Algorithm:     ratelimit.AlgorithmTokenBucket,
		Limit:         2,
		WindowSeconds: 60,
		Burst:         2,
		RefillRate:    0.001,
		UpstreamURL:   upstream.URL,
		Enabled:       true,
	})
	t.Cleanup(func() {
		_ = rdb.Del(ctx, "rl:apikey:"+hash, "rl:tenant:"+tenantID+":policy", "rl:tb:"+tenantID).Err()
	})

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := server.New(log, policy.NewStore(rdb, time.Second), ratelimit.New(rdb), proxy.NewPool(2*time.Second), metrics.New(), rdb)
	gw := httptest.NewServer(srv.Handler())
	defer gw.Close()

	// Missing key
	resp, err := http.Get(gw.URL + "/hello")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing key: got %d", resp.StatusCode)
	}

	client := &http.Client{Timeout: 3 * time.Second}
	do := func() *http.Response {
		req, _ := http.NewRequest(http.MethodGet, gw.URL+"/hello", nil)
		req.Header.Set("X-API-Key", rawKey)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	for i := 0; i < 2; i++ {
		resp := do()
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("request %d: status %d body %s", i+1, resp.StatusCode, body)
		}
		if resp.Header.Get("X-RateLimit-Limit") == "" {
			t.Fatal("expected X-RateLimit-Limit")
		}
	}

	resp = do()
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("expected Retry-After on 429")
	}
	if resp.Header.Get("X-RateLimit-Remaining") != "0" {
		t.Fatalf("remaining = %s", resp.Header.Get("X-RateLimit-Remaining"))
	}
}

func TestHealthAndReady(t *testing.T) {
	rdb := redisClient(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := server.New(log, policy.NewStore(rdb, time.Second), ratelimit.New(rdb), proxy.NewPool(time.Second), metrics.New(), rdb)
	gw := httptest.NewServer(srv.Handler())
	defer gw.Close()

	for _, path := range []string{"/healthz", "/readyz"} {
		resp, err := http.Get(gw.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d", path, resp.StatusCode)
		}
	}
}

func redisClient(t *testing.T) *redis.Client {
	t.Helper()
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Skipf("redis not available: %v", err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

func mustSetJSON(t *testing.T, rdb *redis.Client, key string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := rdb.Set(context.Background(), key, b, 0).Err(); err != nil {
		t.Fatal(err)
	}
}
