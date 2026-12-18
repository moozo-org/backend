package moozo

import (
	"context"
	"time"
)

// RateLimiter counts events per key in fixed windows: at most limit events
// per window, with the count reset at each window boundary. A burst can reach
// twice the limit across a boundary, which is acceptable for its uses.
type RateLimiter interface {
	// Allow records one event for key and reports whether it is within the
	// limit. When it is not, retryAfter is the time left in the window.
	Allow(ctx context.Context, key string, limit int, window time.Duration) (allowed bool, retryAfter time.Duration, err error)
}
