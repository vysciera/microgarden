package httpapi

import (
	"net/http"
	"sync"
	"time"
)

type rateBucket struct {
	count int
	reset time.Time
}
type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]rateBucket
}

func newRateLimiter() *rateLimiter { return &rateLimiter{buckets: map[string]rateBucket{}} }
func (s *Server) rateLimit(name string, limit int, window time.Duration, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := name + ":" + clientAddress(r)
		now := time.Now()
		s.limiter.mu.Lock()
		bucket := s.limiter.buckets[key]
		if now.After(bucket.reset) {
			bucket = rateBucket{reset: now.Add(window)}
		}
		bucket.count++
		s.limiter.buckets[key] = bucket
		s.limiter.mu.Unlock()
		if bucket.count > limit {
			writeError(w, http.StatusTooManyRequests, "too many attempts; try again later")
			return
		}
		next(w, r)
	}
}
