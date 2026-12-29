package proxy

import (
	"context"
	"log/slog"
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
	now := time.Now()
	if !ok {
		newTb := &tokenBucket{tokens: rl.burst, lastRefill: now}
		val = newTb
		rl.buckets[ip] = val
	}
	elapsed := now.Sub(val.lastRefill).Seconds()
	val.tokens += elapsed * rl.rate
	val.tokens = min(val.tokens, rl.burst)
	val.lastRefill = now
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

func (rl *RateLimiter) Cleanup(ctx context.Context, interval time.Duration, ttl time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			rl.mu.Lock()
			deleted := 0
			for key, value := range rl.buckets {
				elapsed := time.Since(value.lastRefill)
				if elapsed > ttl {
					delete(rl.buckets, key)
					deleted++
				}
			}
			rl.mu.Unlock()
			if deleted > 0 {
				slog.Info("cleaned stale buckets", "count", deleted)
			}
		}
	}
}
