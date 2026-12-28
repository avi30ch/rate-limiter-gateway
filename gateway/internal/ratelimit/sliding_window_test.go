package ratelimit

import (
	"context"
	"testing"
	"time"
)

func TestSlidingWindowEnforcesLimit(t *testing.T) {
	rdb := testRedis(t)
	tenant := "sw-limit"
	flushTenant(t, rdb, tenant)
	lim := New(rdb)

	policy := Policy{Algorithm: AlgorithmSlidingWindow, Limit: 4, WindowSeconds: 2}
	ctx := context.Background()

	for i := 0; i < 4; i++ {
		d, err := lim.Allow(ctx, tenant, policy)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Allowed {
			t.Fatalf("request %d should be allowed, remaining=%d", i+1, d.Remaining)
		}
	}

	d, err := lim.Allow(ctx, tenant, policy)
	if err != nil {
		t.Fatal(err)
	}
	if d.Allowed {
		t.Fatal("5th request should be limited")
	}
	if d.RetryAfter < 1 {
		t.Fatalf("expected Retry-After, got %d", d.RetryAfter)
	}
}

func TestSlidingWindowAllowsAfterWindowPasses(t *testing.T) {
	rdb := testRedis(t)
	tenant := "sw-reset"
	flushTenant(t, rdb, tenant)
	lim := New(rdb)

	policy := Policy{Algorithm: AlgorithmSlidingWindow, Limit: 2, WindowSeconds: 1}
	ctx := context.Background()

	for i := 0; i < 2; i++ {
		d, err := lim.Allow(ctx, tenant, policy)
		if err != nil {
			t.Fatal(err)
		}
		if !d.Allowed {
			t.Fatalf("request %d should pass", i+1)
		}
	}

	blocked, err := lim.Allow(ctx, tenant, policy)
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Allowed {
		t.Fatal("should be limited inside the window")
	}

	// Two windows is enough for the previous-window weight to fall to ~0.
	time.Sleep(2100 * time.Millisecond)

	d, err := lim.Allow(ctx, tenant, policy)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Allowed {
		t.Fatal("expected requests to be allowed after the window moved on")
	}
}

func TestUnknownAlgorithm(t *testing.T) {
	rdb := testRedis(t)
	lim := New(rdb)
	_, err := lim.Allow(context.Background(), "x", Policy{Algorithm: "nope"})
	if err == nil {
		t.Fatal("expected error for unknown algorithm")
	}
}
