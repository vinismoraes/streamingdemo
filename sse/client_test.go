package sse

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func stubClient(fn roundTripFunc) Doer {
	return &http.Client{Transport: fn}
}

func sseResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestClient_StreamSuccess(t *testing.T) {
	doer := stubClient(func(req *http.Request) (*http.Response, error) {
		return sseResponse("data: {\"Count\":1,\"Data\":\"hello\"}\ndata: {\"Data\":\"Stream completed\"}\n"), nil
	})

	cfg := DefaultConfig()
	cfg.Health.Enabled = false
	c := newClientWithDoer(cfg, doer)

	var handled []Event
	events, err := c.Stream(context.Background(), Request{Query: "test"}, func(ev Event) error {
		handled = append(handled, ev)
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if len(handled) != 2 {
		t.Fatalf("handler should have been called 2 times, got %d", len(handled))
	}

	snap := c.Metrics()
	if snap.Successes != 1 {
		t.Errorf("expected 1 success metric, got %d", snap.Successes)
	}
}

func TestClient_RetriesOnServerError(t *testing.T) {
	var calls int
	doer := stubClient(func(req *http.Request) (*http.Response, error) {
		calls++
		if calls < 3 {
			return &http.Response{
				StatusCode: http.StatusInternalServerError,
				Header:     http.Header{},
				Body:       io.NopCloser(strings.NewReader("internal error")),
			}, nil
		}
		return sseResponse("data: {\"Data\":\"Stream completed\"}\n"), nil
	})

	cfg := DefaultConfig()
	cfg.MaxRetries = 3
	cfg.Health.Enabled = false
	c := newClientWithDoer(cfg, doer)

	events, err := c.Stream(context.Background(), Request{Query: "test"}, nil)
	if err != nil {
		t.Fatalf("expected success after retries, got %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if calls != 3 {
		t.Fatalf("expected 3 calls (2 failures + 1 success), got %d", calls)
	}

	snap := c.Metrics()
	if snap.Retries != 2 {
		t.Errorf("expected 2 retries, got %d", snap.Retries)
	}
}

func TestClient_CircuitBreakerOpens(t *testing.T) {
	doer := stubClient(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusInternalServerError,
			Header:     http.Header{},
			Body:       io.NopCloser(strings.NewReader("error")),
		}, nil
	})

	cfg := DefaultConfig()
	cfg.MaxRetries = 0
	cfg.Circuit.FailureThreshold = 2
	cfg.Health.Enabled = false
	c := newClientWithDoer(cfg, doer)

	_, _ = c.Stream(context.Background(), Request{Query: "test"}, nil)
	_, _ = c.Stream(context.Background(), Request{Query: "test"}, nil)

	_, err := c.Stream(context.Background(), Request{Query: "test"}, nil)
	if err == nil || !strings.Contains(err.Error(), "circuit breaker") {
		t.Fatalf("expected circuit breaker error, got %v", err)
	}
}

func TestClient_BadContentType(t *testing.T) {
	doer := stubClient(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader("{}")),
		}, nil
	})

	cfg := DefaultConfig()
	cfg.MaxRetries = 0
	cfg.Health.Enabled = false
	c := newClientWithDoer(cfg, doer)

	_, err := c.Stream(context.Background(), Request{Query: "test"}, nil)
	if err == nil || !strings.Contains(err.Error(), "content-type") {
		t.Fatalf("expected content-type error, got %v", err)
	}
}

func TestClassifyError(t *testing.T) {
	tests := []struct {
		msg  string
		want ErrorCategory
	}{
		{"request timeout", ErrTimeout},
		{"circuit breaker open", ErrCircuit},
		{"HTTP 400 bad request", ErrClient},
		{"HTTP 500 internal error", ErrServer},
		{"unexpected content-type", ErrBadResponse},
		{"connection refused", ErrNetwork},
		{"dial tcp failed", ErrNetwork},
		{"stream cancelled", ErrStream},
		{"read error: EOF", ErrStream},
		{"something weird", ErrUnknown},
	}
	for _, tt := range tests {
		got := classifyError(errString(tt.msg))
		if got != tt.want {
			t.Errorf("classifyError(%q) = %q, want %q", tt.msg, got, tt.want)
		}
	}
}

type errString string

func (e errString) Error() string { return string(e) }
