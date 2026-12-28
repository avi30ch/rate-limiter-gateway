package ratelimit

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
)

func TestTokenBucketConcurrentDoesNotExceedBurst(t *testing.T) {
	rdb := testRedis(t)
	tenant := "tb-race"
	flushTenant(t, rdb, tenant)
	lim := New(rdb)

	const burst = 50
	const workers = 200
	policy := Policy{Algorithm: AlgorithmTokenBucket, Burst: burst, RefillRate: 0.001, Limit: burst, WindowSeconds: 60}

	var allowed atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			d, err := lim.Allow(context.Background(), tenant, policy)
			if err != nil {
				t.Errorf("allow: %v", err)
				return
			}
			if d.Allowed {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()

	got := allowed.Load()
	if got != burst {
		t.Fatalf("expected exactly %d allowed requests, got %d", burst, got)
	}
}

func TestSlidingWindowConcurrentDoesNotExceedLimit(t *testing.T) {
	rdb := testRedis(t)
	tenant := "sw-race"
	flushTenant(t, rdb, tenant)
	lim := New(rdb)

	const limit = 40
	const workers = 200
	policy := Policy{Algorithm: AlgorithmSlidingWindow, Limit: limit, WindowSeconds: 30}

	var allowed atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			d, err := lim.Allow(context.Background(), tenant, policy)
			if err != nil {
				t.Errorf("allow: %v", err)
				return
			}
			if d.Allowed {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()

	got := allowed.Load()
	if got != limit {
		t.Fatalf("expected exactly %d allowed requests, got %d", limit, got)
	}
}
