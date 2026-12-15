package proxy

import (
	"net/http"
	"sync/atomic"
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
