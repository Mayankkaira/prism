package proxy

import (
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync/atomic"
)

type Backend struct {
	URL          *url.URL
	ReverseProxy *httputil.ReverseProxy
	alive        atomic.Bool
}

func NewBackend(target *url.URL, transport *http.Transport) *Backend {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.SetXForwarded()
		},
		Transport: transport,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("handler error %v", err)
			http.Error(w, "Bad Gateway", http.StatusBadGateway)
		},
	}
	backend := &Backend{
		URL:          target,
		ReverseProxy: proxy,
	}
	backend.alive.Store(true)
	return backend
}

func (b *Backend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.ReverseProxy.ServeHTTP(w, r)
}

func (b *Backend) SetAlive(alive bool) {
	b.alive.Store(alive)
}

func (b *Backend) IsAlive() bool {
	return b.alive.Load()
}
