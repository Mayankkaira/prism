# prism

A custom HTTP reverse proxy written in Go with round-robin load balancing, background health checks, per-IP token-bucket rate limiting, and structured logging. Uses only the Go standard library.

## Features

- **Round-robin load balancing** across configured upstream backends
- **Active health checks** running in the background to take dead backends out of rotation and bring them back when they recover
- **Per-IP token-bucket rate limiting** with lazy refill, burst support, and `sync.Mutex` protection across the bucket map and individual bucket state
- **TTL-based bucket cleanup** running in a background goroutine to evict idle IPs and prevent unbounded memory growth
- **Connection pooling** via a cloned `http.Transport` with explicit idle connection limits
- **Structured request and lifecycle logging** using `log/slog`
- **Graceful shutdown** on `SIGINT` and `SIGTERM` using `signal.NotifyContext`, stopping the HTTP server, health checks, and rate-limiter cleanup together

## Architecture & Request Flow

Incoming requests pass through the middleware chain in `cmd/prism/main.go`:

1. `LoggingMiddleware` records the HTTP method, path, final status code, latency, and client IP.
2. `limiter.Middleware` checks the per-IP token bucket:
   - Extracts the client IP from `RemoteAddr`.
   - New IPs start with a full bucket (`burst` tokens).
   - Returning IPs lazily refill based on elapsed time since `lastRefill`, capped at `burst`.
   - Requests with at least `1` token consume one and continue; otherwise `prism` immediately returns `429 Too Many Requests` without touching upstream backends.
3. `serverpool` picks the next healthy backend in round-robin order and forwards the request. If no backends are healthy or all fail, it returns `503 Service Unavailable`.

Background goroutines share the shutdown context (`sctx`) created in `main()`:

- `serverpool.HealthCheck(sctx, interval)` probes each backend periodically and logs status changes (`alive=false` / `alive=true`).
- `limiter.Cleanup(sctx, interval, ttl)` wakes up on a `time.Ticker`, locks the limiter mutex once per sweep, removes any bucket idle longer than `ttl`, and logs the evicted count if at least one bucket was deleted.

## Project Layout

```text
prism/
├── cmd/
│   └── prism/
│       └── main.go        # CLI flags, transport config, server timeouts, wiring, signal handling
└── internal/
    └── proxy/             # Backend, ServerPool, health checks, RateLimiter, logging middleware
```

## Prerequisites

- Go `1.27.4` or later

## Getting Started

Clone the repository and run it directly:

```bash
git clone https://github.com/mayankkaira/prism.git
cd prism
go run ./cmd/prism
```

Run with the Go race detector enabled during development:

```bash
go run -race ./cmd/prism
```

Build a standalone binary:

```bash
go build -o prism ./cmd/prism
./prism
```

## CLI Flags

| Flag       | Default                                                             | Description                                   |
| :--------- | :------------------------------------------------------------------ | :-------------------------------------------- |
| `-port`    | `8080`                                                              | Port `prism` listens on                       |
| `-targets` | `http://localhost:9001,http://localhost:9002,http://localhost:9003` | Comma-separated list of upstream backend URLs |

Example with a custom port and backend list:

```bash
go run ./cmd/prism -port 9000 -targets "http://localhost:3001,http://localhost:3002"
```

## Testing & Verification

Before testing, start a small dummy HTTP server written in Go on each target port (default `9001`, `9002`, `9003`). Each one should respond with `200` on both `/` and `/health` (the path `prism` uses for health checks) and log every request it receives. Then start `prism` and run the checks below from a separate terminal.

### 1. Load Balancing & Health Checks

Send spaced-out requests (1 second apart so the rate limiter is not triggered):

**Bash / Zsh:**

```bash
for i in 1 2 3 4; do curl -s -o /dev/null -w "%{http_code}\n" http://localhost:8080; sleep 1; done
```

**Fish:**

```fish
for i in 1 2 3 4; curl -s -o /dev/null -w "%{http_code}\n" http://localhost:8080; sleep 1; end
```

All four should return `200`, and the dummy server logs should show the requests spread across the backends in turn.

Stop one backend (e.g., `9003`) and repeat. `prism` logs `health status change ... alive=false` and continues serving `200` from the remaining backends. Restarting the backend restores it to rotation (`alive=true`).

If no backends are running at all, `prism` returns `503 Service Unavailable`.

### 2. Rate Limiting (Burst & `429`)

Send 8 requests back-to-back with no delay (with default rate `2` req/s and burst `5`):

**Bash / Zsh:**

```bash
for i in 1 2 3 4 5 6 7 8; do curl -s -o /dev/null -w "%{http_code}\n" http://localhost:8080; done
```

**Fish:**

```fish
for i in (seq 1 8); curl -s -o /dev/null -w "%{http_code}\n" http://localhost:8080; end
```

Expected output:

```text
200
200
200
200
200
429
429
429
```

Wait 1 second and send another request to confirm token refill allows traffic through again.

### 3. Static Analysis

```bash
go vet ./...
```

### 4. Graceful Shutdown

Start `prism` with `go run -race ./cmd/prism`, then press `Ctrl+C`. It cancels `sctx`, stops the ticker-based background goroutines, drains in-flight requests, and logs `server shutdown`. The race detector should report no data races.

## Customizing a Fork

Most tunable behavior is configured directly in `cmd/prism/main.go`:

- **Number of backends:** Pass more comma-separated URLs via `-targets` at runtime, or change the default string in `flag.String("targets", ...)`. The server pool scales automatically without code changes.
- **Rate limit & burst cap:** Update `proxy.NewRateLimiter(2, 5)` to your desired sustained `rate` (tokens per second) and `burst` (maximum tokens a single IP can hold at once).
- **Idle bucket cleanup intervals:** Update `limiter.Cleanup(sctx, interval, ttl)` (e.g., `1*time.Minute` sweep interval and `5*time.Minute` TTL). For quick local testing, temporarily lower both to a few seconds (such as `3*time.Second` and `5*time.Second`).
- **Health check interval:** Change the duration passed to `serverpool.HealthCheck(sctx, 5*time.Second)`. Shorter intervals detect failed backends faster at the cost of more frequent probes.
- **Upstream connection pooling:** Adjust `MaxIdleConns` (`50`), `MaxIdleConnsPerHost` (`10`), and `IdleConnTimeout` (`90s`) inside `NewTransport()` to match your expected upstream load.
- **HTTP server timeouts:** Modify `ReadTimeout` (`5s`), `WriteTimeout` (`10s`), and `IdleTimeout` (`120s`) on `http.Server` for slower or long-lived endpoints.
- **Graceful shutdown timeout:** Adjust the `5*time.Second` duration in `context.WithTimeout` before `server.Shutdown(ctx)` if your backends need longer to finish active requests.
- **Log output format:** Replace `slog.NewTextHandler(os.Stdout, nil)` with `slog.NewJSONHandler(os.Stdout, nil)` in `main()` for JSON-structured logs.
- **Client IP behind another proxy:** Rate limiting currently uses `RemoteAddr`. If deploying `prism` behind Cloudflare, Nginx, or a cloud load balancer, update the IP extraction logic in `internal/proxy/ratelimit.go` to read your trusted forwarding header.

## License

MIT
