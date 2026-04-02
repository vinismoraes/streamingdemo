package sse

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// Event represents a single server-sent event parsed from the stream.
type Event struct {
	Count int    `json:"Count,omitempty"`
	Data  string `json:"Data"`
	Error string `json:"error,omitempty"`
}

// EventHandler is called for each successfully parsed event.
// Returning an error stops processing.
type EventHandler func(Event) error

// Processor reads an SSE stream, parses events, and delivers them to a handler.
type Processor struct {
	handler EventHandler
}

// NewProcessor creates a Processor that delivers events to the given handler.
func NewProcessor(handler EventHandler) *Processor {
	return &Processor{handler: handler}
}

// Process reads the SSE stream from r until completion, cancellation, or error.
// It returns all successfully parsed events collected before the stop condition.
func (p *Processor) Process(ctx context.Context, r io.Reader) ([]Event, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var events []Event

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return events, fmt.Errorf("stream cancelled: %w", ctx.Err())
		default:
		}

		line := strings.TrimSpace(scanner.Text())
		if line == "" || !strings.HasPrefix(line, "data: ") {
			continue
		}

		data := strings.TrimPrefix(line, "data: ")
		var ev Event
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			continue
		}

		if ev.Error != "" {
			return events, fmt.Errorf("server error: %s", ev.Error)
		}

		events = append(events, ev)

		if p.handler != nil {
			if err := p.handler(ev); err != nil {
				return events, fmt.Errorf("handler error: %w", err)
			}
		}

		if strings.Contains(ev.Data, "completed") {
			return events, nil
		}
	}

	if err := scanner.Err(); err != nil {
		return events, fmt.Errorf("read error: %w", err)
	}

	return events, nil
}
