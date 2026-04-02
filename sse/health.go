package sse

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// HealthCheckConfig holds health check settings.
type HealthCheckConfig struct {
	Enabled  bool
	Interval time.Duration
	Timeout  time.Duration
	Endpoint string
}

// HealthStatus is the result of a single health check.
type HealthStatus struct {
	Healthy      bool
	StatusCode   int
	ResponseTime time.Duration
	Err          error
}

// HealthChecker performs HTTP health checks against the upstream server.
type HealthChecker struct {
	http     Doer
	baseURL  string
	endpoint string
	timeout  time.Duration
}

// NewHealthChecker creates a new HealthChecker.
func NewHealthChecker(doer Doer, baseURL string, cfg HealthCheckConfig) *HealthChecker {
	return &HealthChecker{
		http:     doer,
		baseURL:  baseURL,
		endpoint: cfg.Endpoint,
		timeout:  cfg.Timeout,
	}
}

// Check performs a health check and returns the result.
func (hc *HealthChecker) Check(ctx context.Context) HealthStatus {
	ctx, cancel := context.WithTimeout(ctx, hc.timeout)
	defer cancel()

	start := time.Now()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, hc.baseURL+hc.endpoint, nil)
	if err != nil {
		return HealthStatus{Err: fmt.Errorf("create health request: %w", err)}
	}

	resp, err := hc.http.Do(req)
	if err != nil {
		return HealthStatus{
			ResponseTime: time.Since(start),
			Err:          fmt.Errorf("health check failed: %w", err),
		}
	}
	defer resp.Body.Close()

	return HealthStatus{
		Healthy:      resp.StatusCode == http.StatusOK,
		StatusCode:   resp.StatusCode,
		ResponseTime: time.Since(start),
	}
}
