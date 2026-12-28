package ratelimit

import (
	"context"
	"testing"
	"time"
)

func TestTokenBucketAllowsBurstThenBlocks(t *testing.T) {
	rdb := testRedis(t)
	tenant := "tb-burst"
	flushTenant(t, rdb, tenant)
	lim := New(rdb)

	policy := Policy{Algorithm: AlgorithmTokenBucket, Burst: 5, RefillRate: 0.1, Limit: 5, WindowSeconds: 60}
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		d, err := lim.Allow(ctx, tenant, policy)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Allowed {
			t.Fatalf("request %d should be allowed", i+1)
		}
		if d.Limit != 5 {
			t.Fatalf("limit header should be burst, got %d", d.Limit)
		}
	}

	d, err := lim.Allow(ctx, tenant, policy)
	if err != nil {
		t.Fatal(err)
	}
	if d.Allowed {
		t.Fatal("6th request should be limited")
	}
	if d.RetryAfter < 1 {
		t.Fatalf("expected Retry-After >= 1, got %d", d.RetryAfter)
	}
	if d.Remaining != 0 {
		t.Fatalf("remaining should be 0, got %d", d.Remaining)
	}
}

func TestTokenBucketRefillsOverTime(t *testing.T) {
	rdb := testRedis(t)
	tenant := "tb-refill"
	flushTenant(t, rdb, tenant)
	lim := New(rdb)

	policy := Policy{Algorithm: AlgorithmTokenBucket, Burst: 2, RefillRate: 10, Limit: 2, WindowSeconds: 1}
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		d, err := lim.Allow(ctx, tenant, policy)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Allowed {
			t.Fatalf("initial request %d should pass", i+1)
		}
	}

	blocked, err := lim.Allow(ctx, tenant, policy)
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Allowed {
		t.Fatal("bucket should be empty")
	}

	time.Sleep(250 * time.Millisecond)

	d, err := lim.Allow(ctx, tenant, policy)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Allowed {
		t.Fatal("expected a token to refill after waiting")
	}
}
