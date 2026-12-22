// Package ratelimit provides a small per-key token-bucket limiter used to
// protect sensitive endpoints such as login and refresh (SECURITY.md §2, §9).
package ratelimit

import (
	"net"
	"net/http"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/restaurant-saas/api/internal/apperr"
	"github.com/restaurant-saas/api/internal/httpx"
)

// KeyFunc derives the rate-limit bucket key for a request.
type KeyFunc func(*http.Request) string

// ClientIPKey buckets requests by client IP.
func ClientIPKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type bucket struct {
	limiter *rate.Limiter
	seen    time.Time
}

// Limiter is a per-key token-bucket limiter with opportunistic cleanup.
type Limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket

	limit rate.Limit
	burst int
	ttl   time.Duration
}

// New creates a Limiter allowing perMinute requests per key with the given burst.
func New(perMinute, burst int) *Limiter {
	if perMinute <= 0 {
		perMinute = 1
	}
	if burst <= 0 {
		burst = perMinute
	}
	return &Limiter{
		buckets: make(map[string]*bucket),
		limit:   rate.Limit(float64(perMinute) / 60.0),
		burst:   burst,
		ttl:     10 * time.Minute,
	}
}

// Allow reports whether the key may proceed, consuming one token if so.
func (l *Limiter) Allow(key string) bool {
	if l == nil {
		return true
	}

	now := time.Now()

	l.mu.Lock()
	defer l.mu.Unlock()

	l.evictStaleLocked(now)

	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{limiter: rate.NewLimiter(l.limit, l.burst)}
		l.buckets[key] = b
	}
	b.seen = now

	return b.limiter.AllowN(now, 1)
}

func (l *Limiter) evictStaleLocked(now time.Time) {
	if len(l.buckets) < 1024 {
		return
	}
	for key, b := range l.buckets {
		if now.Sub(b.seen) > l.ttl {
			delete(l.buckets, key)
		}
	}
}

// Middleware rejects requests that exceed the limit with a stable error envelope.
func (l *Limiter) Middleware(key KeyFunc) func(http.Handler) http.Handler {
	if key == nil {
		key = ClientIPKey
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !l.Allow(key(r)) {
				httpx.Fail(w, r, apperr.RateLimited("Terlalu banyak percobaan. Coba lagi nanti."))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
