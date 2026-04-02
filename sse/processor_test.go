package sse

import (
	"context"
	"strings"
	"testing"
)

func TestProcessor_ParsesEvents(t *testing.T) {
	stream := sseLines(
		`data: {"Count":1,"Data":"hello"}`,
		`data: {"Count":2,"Data":"world"}`,
		`data: {"Data":"Stream completed"}`,
	)

	var called int
	p := NewProcessor(func(ev Event) error {
		called++
		return nil
	})

	events, err := p.Process(context.Background(), strings.NewReader(stream))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 3 {
		t.Fatalf("expected 3 events, got %d", len(events))
	}
	if called != 3 {
		t.Fatalf("expected handler called 3 times, got %d", called)
	}
	if events[0].Count != 1 || events[0].Data != "hello" {
		t.Errorf("event 0 = %+v, want Count=1 Data=hello", events[0])
	}
}

func TestProcessor_SkipsMalformedJSON(t *testing.T) {
	stream := sseLines(
		`data: not-json`,
		`data: {"Count":1,"Data":"valid"}`,
		`data: {"Data":"Stream completed"}`,
	)

	p := NewProcessor(nil)
	events, err := p.Process(context.Background(), strings.NewReader(stream))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events (skip malformed), got %d", len(events))
	}
}

func TestProcessor_SkipsBlankAndNonDataLines(t *testing.T) {
	stream := sseLines(
		``,
		`: comment`,
		`event: ping`,
		`data: {"Count":1,"Data":"ok"}`,
		`data: {"Data":"Stream completed"}`,
	)

	p := NewProcessor(nil)
	events, err := p.Process(context.Background(), strings.NewReader(stream))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
}

func TestProcessor_ReturnsOnServerError(t *testing.T) {
	stream := sseLines(
		`data: {"Count":1,"Data":"ok"}`,
		`data: {"error":"something broke"}`,
		`data: {"Count":2,"Data":"should not reach"}`,
	)

	p := NewProcessor(nil)
	events, err := p.Process(context.Background(), strings.NewReader(stream))
	if err == nil || !strings.Contains(err.Error(), "something broke") {
		t.Fatalf("expected server error, got %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event before error, got %d", len(events))
	}
}

func TestProcessor_RespectsContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	stream := sseLines(`data: {"Count":1,"Data":"hello"}`)
	p := NewProcessor(nil)
	_, err := p.Process(ctx, strings.NewReader(stream))
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("expected cancellation error, got %v", err)
	}
}

func TestProcessor_NilHandler(t *testing.T) {
	stream := sseLines(
		`data: {"Count":1,"Data":"hello"}`,
		`data: {"Data":"Stream completed"}`,
	)

	p := NewProcessor(nil)
	events, err := p.Process(context.Background(), strings.NewReader(stream))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
}

func TestProcessor_EmptyStream(t *testing.T) {
	p := NewProcessor(nil)
	events, err := p.Process(context.Background(), strings.NewReader(""))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("expected 0 events, got %d", len(events))
	}
}

func sseLines(ss ...string) string {
	return strings.Join(ss, "\n") + "\n"
}
