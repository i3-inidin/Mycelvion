// Streams of Server-Sent Events: every event is checked against the contract before the caller sees
// it, and a stream that falls silent counts as broken.

package client

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/eventstream"
)

var (
	// errSilent ends a stream on which nothing came for too long.
	errSilent = errors.New("the stream is silent")
	errEnded  = errors.New("the stream ended")
)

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
	events := eventstream.NewReader(stream, func() { watchdog.Reset(silence) })
	for {
		event, err := events.Next()
		if errors.Is(err, io.EOF) {
			err = errEnded
		}
		if err != nil {
			return c.unreachable(ctx, errors.Join(err, context.Cause(ctx)))
		}
		if err := c.deliver(ctx, operation, event, onEvent); err != nil {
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
	ctx context.Context, operation *contract.Operation, event eventstream.Event,
	onEvent func(name string, data []byte) error,
) error {
	if _, known := operation.Events[event.Name]; !known {
		return nil
	}
	if err := operation.CheckEvent(event.Name, event.Data); err != nil {
		return c.badResponse(operation, err)
	}
	if event.Name != problem.Event {
		return onEvent(event.Name, event.Data)
	}
	received, err := problem.Decode(event.Data)
	if err != nil {
		return c.badResponse(operation, err)
	}
	return c.refused(ctx, operation, received)
}
