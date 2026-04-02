package sse

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Request is the body sent to the streaming endpoint.
type Request struct {
	Query string `json:"query"`
}

// Config holds all client settings.
type Config struct {
	BaseURL    string
	Endpoint   string
	Timeout    time.Duration
	MaxRetries int

	Circuit CircuitBreakerConfig
	HTTP    HTTPTransportConfig
	Health  HealthCheckConfig
}

// HTTPTransportConfig controls connection pooling.
type HTTPTransportConfig struct {
	MaxIdleConns        int
	MaxIdleConnsPerHost int
	IdleConnTimeout     time.Duration
}

// DefaultConfig returns sensible defaults for local development.
func DefaultConfig() Config {
	return Config{
		BaseURL:    "http://localhost:8000",
		Endpoint:   "/trigger_invocation",
		Timeout:    30 * time.Second,
		MaxRetries: 3,
		Circuit: CircuitBreakerConfig{
			FailureThreshold: 3,
			RecoveryTimeout:  30 * time.Second,
		},
		HTTP: HTTPTransportConfig{
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 10,
			IdleConnTimeout:     90 * time.Second,
		},
		Health: HealthCheckConfig{
			Enabled:  true,
			Interval: 30 * time.Second,
			Timeout:  5 * time.Second,
			Endpoint: "/health",
		},
	}
}

// Doer abstracts http.Client for testing.
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Client is a resilient SSE streaming client with circuit breaker,
// retry logic, and metrics collection.
type Client struct {
	http    Doer
	config  Config
	circuit *CircuitBreaker
	metrics *Metrics
	health  *HealthChecker
}

// NewClient creates a Client from the given config.
func NewClient(cfg Config) *Client {
	transport := &http.Transport{
		MaxIdleConns:        cfg.HTTP.MaxIdleConns,
		MaxIdleConnsPerHost: cfg.HTTP.MaxIdleConnsPerHost,
		IdleConnTimeout:     cfg.HTTP.IdleConnTimeout,
	}

	c := &Client{
		http:    &http.Client{Transport: transport, Timeout: cfg.Timeout},
		config:  cfg,
		circuit: NewCircuitBreaker(cfg.Circuit),
		metrics: NewMetrics(),
	}

	if cfg.Health.Enabled {
		c.health = NewHealthChecker(c.http, cfg.BaseURL, cfg.Health)
	}

	return c
}

func newClientWithDoer(cfg Config, doer Doer) *Client {
	return &Client{
		http:    doer,
		config:  cfg,
		circuit: NewCircuitBreaker(cfg.Circuit),
		metrics: NewMetrics(),
	}
}

// Stream sends a request and processes the SSE response.
// It retries on transient errors up to MaxRetries times,
// respecting the circuit breaker state.
func (c *Client) Stream(ctx context.Context, req Request, handler EventHandler) ([]Event, error) {
	var lastErr error
	var lastEvents []Event

	for attempt := 0; attempt <= c.config.MaxRetries; attempt++ {
		if err := c.circuit.Allow(); err != nil {
			c.metrics.RecordFailure(ErrCircuit)
			return nil, fmt.Errorf("circuit breaker open: %w", err)
		}

		if attempt > 0 {
			c.metrics.RecordRetry()
			backoff := c.backoff(attempt)
			select {
			case <-ctx.Done():
				return lastEvents, fmt.Errorf("cancelled during retry backoff: %w", ctx.Err())
			case <-time.After(backoff):
			}
		}

		events, err := c.doStream(ctx, req, handler)
		if err == nil {
			c.circuit.RecordSuccess()
			c.metrics.RecordSuccess()
			return events, nil
		}

		lastErr = err
		lastEvents = events
		c.circuit.RecordFailure()
		c.metrics.RecordFailure(classifyError(err))

		if ctx.Err() != nil {
			return lastEvents, err
		}
	}

	return lastEvents, fmt.Errorf("failed after %d retries: %w", c.config.MaxRetries, lastErr)
}

// Metrics returns a snapshot of current metrics.
func (c *Client) Metrics() Snapshot {
	return c.metrics.Snapshot()
}

// CheckHealth performs an on-demand health check.
func (c *Client) CheckHealth(ctx context.Context) HealthStatus {
	if c.health == nil {
		return HealthStatus{Healthy: false, Err: fmt.Errorf("health checks disabled")}
	}
	return c.health.Check(ctx)
}

// Close releases resources held by the client.
func (c *Client) Close() {
	if hc, ok := c.http.(*http.Client); ok {
		hc.CloseIdleConnections()
	}
}

func (c *Client) doStream(ctx context.Context, req Request, handler EventHandler) ([]Event, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.config.BaseURL+c.config.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Cache-Control", "no-cache")
	httpReq.Header.Set("Connection", "keep-alive")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(respBody))
	}

	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		return nil, fmt.Errorf("unexpected content-type: %s", ct)
	}

	p := NewProcessor(handler)
	return p.Process(ctx, resp.Body)
}

func (c *Client) backoff(attempt int) time.Duration {
	base := time.Duration(attempt*attempt) * time.Second
	jitter := time.Duration(attempt) * 500 * time.Millisecond
	return base + jitter
}

func classifyError(err error) ErrorCategory {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "timeout"):
		return ErrTimeout
	case strings.Contains(msg, "circuit breaker"):
		return ErrCircuit
	case strings.Contains(msg, "HTTP 4"):
		return ErrClient
	case strings.Contains(msg, "HTTP 5"):
		return ErrServer
	case strings.Contains(msg, "content-type"):
		return ErrBadResponse
	case strings.Contains(msg, "connection") || strings.Contains(msg, "dial"):
		return ErrNetwork
	case strings.Contains(msg, "stream") || strings.Contains(msg, "read error"):
		return ErrStream
	default:
		return ErrUnknown
	}
}
