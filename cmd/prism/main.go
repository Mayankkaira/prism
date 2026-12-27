package main

import (
	"context"
	"errors"
	"flag"
	"log"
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
			log.Fatalf("url parse: %v", err)
		}
		if targetURL.Scheme == "" || targetURL.Host == "" {
			log.Fatal("invalid url")
		}
		backend := proxy.NewBackend(targetURL, transport)
		backends = append(backends, backend)
	}
	if len(backends) == 0 {
		log.Fatalln("backend length cannot be 0")
	}
	serverpool := proxy.NewServerPool(backends)
	handler := proxy.LoggingMiddleware(serverpool)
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
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server side error: %v", err)
		}
	}()
	<-sctx.Done()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Fatalf("forced shutdown %v", err)
	}
	log.Println("server shutdown")
}
