// Sending: everything that was collected goes to the collector again and again. Telemetry is not
// evidence (K15 HLD 3): when nobody takes it, the unit goes on, and its health report says so.

package telemetry

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"
)

const (
	// batchSize is how many steps or lines one message holds.
	batchSize = 500
	// lastTime is what a unit that ends takes to send the rest.
	lastTime = 3 * time.Second
	// maxAnswer bounds what is read of the collector's answer.
	maxAnswer = 64 << 10
)

// ErrRefused is wrapped when the collector does not accept a message. Sending it again does not help.
var ErrRefused = errors.New("the collector refuses the message")

// Send delivers one message. The path is that of OTLP over HTTP, e.g. /v1/metrics.
type Send func(ctx context.Context, path string, message []byte) error

// Over returns the way to a collector at an address without a path.
func Over(client *http.Client, address string) Send {
	return func(ctx context.Context, path string, message []byte) error {
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, address+path, bytes.NewReader(message))
		if err != nil {
			return fmt.Errorf("prepare telemetry: %w", err)
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := client.Do(request)
		if err != nil {
			return fmt.Errorf("the collector does not answer: %w", err)
		}
		defer func() { _ = response.Body.Close() }()
		content, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
		if err != nil {
			return fmt.Errorf("read the answer of the collector: %w", err)
		}
		return judge(response.StatusCode, content)
	}
}

// judge says whether an answer means that the message has arrived. The protocol names the states after
// which it helps to send a message again; after every other one it does not.
func judge(status int, content []byte) error {
	switch status {
	case http.StatusOK:
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return fmt.Errorf("the collector answers with status %d", status)
	default:
		return fmt.Errorf("%w: status %d", ErrRefused, status)
	}
	var answer struct {
		Partly struct {
			Reason string `json:"errorMessage"`
		} `json:"partialSuccess"`
	}
	if err := json.Unmarshal(content, &answer); err != nil {
		return fmt.Errorf("the answer of the collector is not of OTLP: %w", err)
	}
	if answer.Partly.Reason != "" {
		return fmt.Errorf("%w in part: %s", ErrRefused, cover(answer.Partly.Reason))
	}
	return nil
}

// Run sends what was collected until the context ends, and then the rest. The pause is the longest
// time between two reports.
func (r *Reporter) Run(ctx context.Context, pause time.Duration, send Send) {
	ticker := time.NewTicker(pause)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			last, cancel := context.WithTimeout(context.WithoutCancel(ctx), lastTime)
			defer cancel()
			r.deliver(last, send)
			return
		case <-ticker.C:
		case <-r.wake:
		}
		r.deliver(ctx, send)
	}
}

// hurry ends the pause when a full batch waits. The lock is held.
func (r *Reporter) hurry(waiting int) {
	if waiting%batchSize != 0 {
		return
	}
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// deliver sends one report: all measurements, and the steps and lines that wait.
func (r *Reporter) deliver(ctx context.Context, send Send) {
	r.mu.Lock()
	before := slices.Clone(r.before)
	r.mu.Unlock()
	for _, set := range before {
		set()
	}
	from, by := resource{r.source}, scope{"mycelvion"}
	err := errors.Join(
		transmit(ctx, send, "/v1/metrics", metricMessage{[]metricResource{{
			from, []metricScope{{by, r.measurements(time.Now())}},
		}}}),
		empty(r, "step", &r.steps, func(batch []span) error {
			return transmit(ctx, send, "/v1/traces", spanMessage{[]spanResource{{from, []spanScope{{by, batch}}}}})
		}),
		empty(r, "line", &r.lines, func(batch []logRecord) error {
			return transmit(ctx, send, "/v1/logs", logMessage{[]logResource{{from, []logScope{{by, batch}}}}})
		}),
	)
	r.mu.Lock()
	r.failure = err
	r.mu.Unlock()
}

// transmit encodes and sends one message.
func transmit(ctx context.Context, send Send, path string, message any) error {
	encoded, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("encode telemetry: %w", err)
	}
	return send(ctx, path, encoded)
}

// empty sends a queue in batches. A batch that did not arrive stays for the next report; one that the
// collector refuses is lost.
func empty[T any](r *Reporter, kind string, waiting *queue[T], send func(batch []T) error) error {
	for {
		r.mu.Lock()
		batch := waiting.first(batchSize)
		r.mu.Unlock()
		if len(batch) == 0 {
			return nil
		}
		err := send(batch)
		if err != nil && !errors.Is(err, ErrRefused) {
			return err
		}
		r.mu.Lock()
		waiting.remove(len(batch))
		if err != nil {
			r.lose(kind, len(batch))
		}
		r.mu.Unlock()
		if err != nil {
			return err
		}
	}
}
