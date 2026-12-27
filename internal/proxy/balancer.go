package proxy

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

type ServerPool struct {
	backends []*Backend
	current  atomic.Uint64
}
type contextKey int

const (
	attemptsKey contextKey = iota
)

func NewServerPool(servers []*Backend) *ServerPool {
	sp := &ServerPool{backends: servers}
	for _, backend := range sp.backends {
		backend.ReverseProxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			slog.Error("backend failed", "backend", backend.URL.String(), "err", err)
			backend.SetAlive(false)
			attempts := getAttempts(r)
			if attempts >= len(sp.backends) {
				slog.Warn("max retries reached", "path", r.URL.Path, "attempts", attempts)
				http.Error(w, "service unavailable", http.StatusServiceUnavailable)
				return
			}
			ctx := context.WithValue(r.Context(), attemptsKey, attempts+1)
			sp.ServeHTTP(w, r.WithContext(ctx))
		}
	}
	return sp
}

func (s *ServerPool) GetNextPeer() *Backend {
	if len(s.backends) == 0 {
		return nil
	}
	healthy := make([]*Backend, 0, len(s.backends))
	for _, peer := range s.backends {
		if peer.IsAlive() {
			healthy = append(healthy, peer)
		}
	}
	if len(healthy) == 0 {
		return nil
	}
	idx := int(s.current.Add(1) % uint64(len(healthy)))
	return healthy[idx]
}

func (s *ServerPool) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	peer := s.GetNextPeer()
	if peer == nil {
		http.Error(w, "service unavailable", http.StatusServiceUnavailable)
		return
	}
	peer.ServeHTTP(w, r)
}

func isBackendAlive(ctx context.Context, client *http.Client, b *Backend) bool {
	healthURL := b.URL.JoinPath("/health").String()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, healthURL, nil)
	if err != nil {
		return false
	}
	resp, err := client.Do(request)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (s *ServerPool) HealthCheck(ctx context.Context, interval time.Duration) {
	client := &http.Client{
		Timeout: 2 * time.Second,
	}
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			var wg sync.WaitGroup
			for _, backend := range s.backends {
				wg.Add(1)
				go func(b *Backend) {
					defer wg.Done()
					alive := isBackendAlive(ctx, client, b)
					if alive != b.IsAlive() {
						slog.Info("health status change", "backend", b.URL.String(), "alive", alive)
					}
					b.SetAlive(alive)
				}(backend)
			}
			wg.Wait()
			timer.Reset(interval)
		}
	}
}

func getAttempts(r *http.Request) int {
	value := r.Context().Value(attemptsKey)
	val, ok := value.(int)
	if !ok {
		return 0
	}
	return val
}
