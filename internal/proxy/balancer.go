package proxy

import (
	"context"
	"log"
	"net/http"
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

func isBackendAlive(client *http.Client, b *Backend) bool {
	healthURL := b.URL.JoinPath("/health").String()
	resp, err := client.Get(healthURL)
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
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, backend := range s.backends {
				alive := isBackendAlive(client, backend)
				if alive != backend.IsAlive() {
					log.Printf("change in health status %v of %v", alive, backend.URL)
				}
				backend.SetAlive(alive)
			}
		}
	}
}
