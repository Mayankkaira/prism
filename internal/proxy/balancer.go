package proxy

import (
	"context"
	"log"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

type ServerPool struct {
	backends []*Backend
	current  atomic.Uint64
}

func NewServerPool(servers []*Backend) *ServerPool {
	sp := &ServerPool{backends: servers}
	return sp
}

func (s *ServerPool) NextIndex() int {
	if len(s.backends) == 0 {
		return -1
	}
	return int(s.current.Add(1) % uint64(len(s.backends)))
}

func (s *ServerPool) GetNextPeer() *Backend {
	if len(s.backends) == 0 {
		return nil
	}
	next := s.NextIndex()
	for i := 0; i < len(s.backends); i++ {
		idx := (next + i) % len(s.backends)
		peer := s.backends[idx]
		alive := peer.IsAlive()
		if alive {
			return peer
		}
	}
	return nil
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
		return nil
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
					alive := isBackendAlive(client, backend)
					if alive != backend.IsAlive() {
						log.Printf("change in health status %v of %v", alive, backend.URL)
					}
					backend.SetAlive(alive)
				}(backend)
			}
			wg.Wait()
			timer.Reset(interval)
		}
	}
}
