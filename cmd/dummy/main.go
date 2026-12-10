package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

func responseAll(port int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "Port: %d | Method: %s | Path: %s | X-Forwarded-For: %s | X-Forwarded-Host: %s\n", port, r.Method, r.URL.Path, r.Header.Get("X-Forwarded-For"), r.Header.Get("X-Forwarded-Host"))
	}
}

func Health(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func main() {
	port := flag.Int("port", 9001, "port no.")
	flag.Parse()
	newport := strconv.Itoa(*port)
	mux := http.NewServeMux()
	mux.HandleFunc("/", responseAll(*port))
	mux.HandleFunc("/health", Health)
	server := &http.Server{
		Addr:         ":" + newport,
		Handler:      mux,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  120 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server side error %v", err)
		}
	}()
	<-ctx.Done()
	sctx, cancle := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancle()
	if err := server.Shutdown(sctx); err != nil {
		log.Fatalf("force full shutdown %v", err)
	}
	log.Println("server shutdown")
}
