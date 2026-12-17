package mongodb

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRateLimiter(t *testing.T) {
	repo := newRepository(t)
	const limit = 5
	window := time.Hour

	var allowed atomic.Int32
	var wg sync.WaitGroup
	for range 3 * limit {
		wg.Go(func() {
			ok, retryAfter, err := repo.Allow(t.Context(), "test:key", limit, window)
			if err != nil {
				t.Error(err)
				return
			}
			if ok {
				allowed.Add(1)
			} else if retryAfter <= 0 || retryAfter > window {
				t.Errorf("retryAfter = %v, want within the window", retryAfter)
			}
		})
	}
	wg.Wait()
	if n := allowed.Load(); n != limit {
		t.Errorf("allowed %d events, want %d", n, limit)
	}

	if ok, _, err := repo.Allow(t.Context(), "test:other", limit, window); err != nil || !ok {
		t.Errorf("other key: allowed = %v, %v; want true", ok, err)
	}
}
