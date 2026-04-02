# streamingdemo

A Go client for consuming Server-Sent Events (SSE) streams with built-in resilience: circuit breaker, exponential backoff retries, health checks, and metrics.

## Structure

```
main.go          CLI entrypoint
sse/
  client.go      Resilient streaming client (retry, backoff, circuit breaker)
  circuit.go     Circuit breaker (closed / open / half-open)
  processor.go   SSE line parser with pluggable event handler
  metrics.go     Lock-free counters + error breakdown
  health.go      HTTP health checker
  *_test.go      Unit tests
```

## Quick start

```bash
# Run tests
make test

# Build
make build

# Run (expects an SSE server on localhost:8000)
make run
```

## Configuration

All settings live in `sse.Config` with sensible defaults:

```go
cfg := sse.DefaultConfig()
cfg.BaseURL = "http://my-server:8080"
cfg.MaxRetries = 5
cfg.Circuit.FailureThreshold = 5
```

## Usage

```go
client := sse.NewClient(sse.DefaultConfig())
defer client.Close()

events, err := client.Stream(ctx, sse.Request{Query: "hello"}, func(ev sse.Event) error {
    fmt.Printf("[%d] %s\n", ev.Count, ev.Data)
    return nil
})
```

The handler callback fires for each event as it arrives. Events are also collected and returned for post-processing.

## Design

- **Circuit breaker** stops hammering a failing server. Opens after N consecutive failures, closes again after a recovery timeout.
- **Exponential backoff** with jitter prevents thundering herd on retries.
- **Metrics** are tracked with atomic counters (lock-free hot path) and a mutex-protected error breakdown map.
- **Health checks** run against a configurable endpoint before streaming starts.
- **Testable** via a `Doer` interface so tests use in-memory stubs with zero network I/O.

## License

MIT
