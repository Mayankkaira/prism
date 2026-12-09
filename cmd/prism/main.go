package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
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
	port := flag.Int("port", 8080, "port no")
	target := flag.String("target", "http://localhost:9001", "target url")
	flag.Parse()
	targetURL, err := url.Parse(*target)
	if err != nil {
		log.Fatalf("url parse: %v", err)
		return
	}
	if targetURL.Scheme == "" || targetURL.Host == "" {
		log.Fatal("invalid url")
		return
	}
	backend := proxy.NewBackend(targetURL, NewTransport())
	num := strconv.Itoa(*port)
	server := &http.Server{
		Addr:         ":" + num,
		Handler:      backend,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
	sctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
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
