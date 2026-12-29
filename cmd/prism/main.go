package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/mayankkaira/prism/internal/proxy"
)

func NewTransport() *http.Transport {
	val, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		val = &http.Transport{}
	}
	transport := val.Clone()
	transport.MaxIdleConns = 50
	transport.MaxIdleConnsPerHost = 10
	transport.IdleConnTimeout = 90 * time.Second
	transport.ResponseHeaderTimeout = 3 * time.Second
	return transport
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, nil)))
	port := flag.Int("port", 8080, "port no")
	targets := flag.String("targets", "http://localhost:9001,http://localhost:9002,http://localhost:9003", "target url")
	flag.Parse()
	transport := NewTransport()
	urls := strings.Split(*targets, ",")
	backends := []*proxy.Backend{}
	for _, raw := range urls {
		rawURL := strings.TrimSpace(raw)
		if rawURL == "" {
			continue
		}
		targetURL, err := url.Parse(rawURL)
		if err != nil {
			slog.Error("url parse failed", "url", rawURL, "err", err)
			os.Exit(1)
		}
		if targetURL.Scheme == "" || targetURL.Host == "" {
			slog.Error("invalid url", "url", rawURL)
			os.Exit(1)
		}
		backend := proxy.NewBackend(targetURL, transport)
		backends = append(backends, backend)
	}
	if len(backends) == 0 {
		slog.Error("backend length cannot be 0")
		os.Exit(1)
	}
	serverpool := proxy.NewServerPool(backends)
	limiter := proxy.NewRateLimiter(2, 5)
	handler := proxy.LoggingMiddleware(limiter.Middleware(serverpool))
	num := strconv.Itoa(*port)
	server := &http.Server{
		Addr:         ":" + num,
		Handler:      handler,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
	sctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go serverpool.HealthCheck(sctx, 5*time.Second)
	go limiter.Cleanup(sctx, 1*time.Minute, 5*time.Minute)
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server error", "err", err)
			os.Exit(1)
		}
	}()
	<-sctx.Done()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		slog.Error("forced shutdown", "err", err)
		os.Exit(1)
	}
	slog.Info("server shutdown")
}
