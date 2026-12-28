package proxy

import (
	"net"
	"net/http"
	"sync"
	"time"
)

type tokenBucket struct {
	tokens     float64
	lastRefill time.Time
}

type RateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*tokenBucket
	rate    float64
	burst   float64
}

func NewRateLimiter(rate, burst float64) *RateLimiter {
	bucket := make(map[string]*tokenBucket)
	return &RateLimiter{buckets: bucket, rate: rate, burst: burst}
}

func (rl *RateLimiter) Allow(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	val, ok := rl.buckets[ip]
	if !ok {
		newTb := &tokenBucket{tokens: rl.burst, lastRefill: time.Now()}
		val = newTb
		rl.buckets[ip] = val
	}
	elapsed := time.Since(val.lastRefill).Seconds()
	val.tokens += elapsed * rl.rate
	val.tokens = min(val.tokens, rl.burst)
	val.lastRefill = time.Now()
	if val.tokens < 1 {
		return false
	}
	val.tokens -= 1
	return true
}

func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		resp := rl.Allow(host)
		if !resp {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}
