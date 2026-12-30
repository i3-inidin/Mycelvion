// Streams of Server-Sent Events: every event is checked against the contract before the caller sees
// it, and a stream that falls silent counts as broken.

package client

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

// maxEvent bounds one event of a stream.
const maxEvent = 4 << 20

// errSilent ends a stream on which nothing came for too long.
var errSilent = errors.New("the stream is silent")

// Watch opens a stream and hands each event to onEvent, in order, until the stream ends. It always
// returns an error: the provider's, that of onEvent, or that the stream broke, ended or was silent
// for longer than the given time. An event the contract does not name is skipped, like an unknown
// field. The event error of a contract is the provider's error, as if it had refused the call.
func (c *Client) Watch(
	ctx context.Context, id string, input Input, silence time.Duration,
	onEvent func(name string, data []byte) error,
) error {
	operation, call, err := c.prepare(ctx, id, &input)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	// Until the answer begins the time limit of the provider counts, afterwards the silence.
	watchdog := time.AfterFunc(c.provider.Timeout, func() { cancel(errSilent) })
	defer watchdog.Stop()
	var stream io.ReadCloser
	err = measured(ctx, c.provider.Workload, operation, call, func(call callctx.Call) error {
		var err error
		stream, err = c.open(ctx, operation, call, input)
		return err
	})
	if err != nil {
		return err
	}
	defer func() { _ = stream.Close() }()
	watchdog.Reset(silence)
	events := newEventReader(stream, func() { watchdog.Reset(silence) })
	for {
		name, data, err := events.next()
		if err != nil {
			return c.unreachable(ctx, errors.Join(err, context.Cause(ctx)))
		}
		if err := c.deliver(operation, name, data, onEvent); err != nil {
			return err
		}
	}
}

// open asks for a stream and returns it when the provider has agreed.
func (c *Client) open(
	ctx context.Context, operation *contract.Operation, call callctx.Call, input Input,
) (io.ReadCloser, error) {
	response, err := c.send(ctx, operation, call, input)
	if err != nil {
		return nil, err
	}
	if response.StatusCode >= http.StatusBadRequest {
		err = c.passOn(ctx, operation, response)
	} else if bad := operation.CheckStream(response.StatusCode, response.Header.Get("Content-Type")); bad != nil {
		err = c.badResponse(operation, bad)
	}
	if err != nil {
		_ = response.Body.Close()
		return nil, err
	}
	return response.Body, nil
}

// deliver checks an event and hands it on.
func (c *Client) deliver(
	operation *contract.Operation, name string, data []byte, onEvent func(name string, data []byte) error,
) error {
	if _, known := operation.Events[name]; !known {
		return nil
	}
	if err := operation.CheckEvent(name, data); err != nil {
		return c.badResponse(operation, err)
	}
	if name != problem.Event {
		return onEvent(name, data)
	}
	received, err := problem.Decode(data)
	if err != nil {
		return c.badResponse(operation, err)
	}
	return c.refused(operation, received)
}

// eventReader splits a stream into events.
type eventReader struct {
	lines *bufio.Scanner
	alive func()
}

// newEventReader reads events; alive is called for every line, also for keep-alive comments.
func newEventReader(stream io.Reader, alive func()) *eventReader {
	lines := bufio.NewScanner(stream)
	lines.Buffer(nil, maxEvent)
	return &eventReader{lines, alive}
}

// next returns the next event. The end of the stream is an error.
func (r *eventReader) next() (string, []byte, error) {
	var name string
	var data [][]byte
	size := 0
	for r.lines.Scan() {
		r.alive()
		field, value, _ := strings.Cut(r.lines.Text(), ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			name = value
		case "data":
			if size += len(value); size > maxEvent {
				return "", nil, fmt.Errorf("event of more than %d bytes", maxEvent)
			}
			data = append(data, []byte(value))
		case "":
			// A comment also has no field name; only an empty line after data ends an event.
			if r.lines.Text() == "" && len(data) > 0 {
				return name, bytes.Join(data, []byte("\n")), nil
			}
		}
	}
	if err := r.lines.Err(); err != nil {
		return "", nil, fmt.Errorf("read stream: %w", err)
	}
	return "", nil, errors.New("the stream ended")
}
