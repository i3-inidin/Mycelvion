// Server-Sent Events: a stream of JSON messages with keep-alives, ended by the caller or the unit.

package server

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
)

// eventTimeout is how long a caller may take to accept one event.
const eventTimeout = 10 * time.Second

// Events writes to one stream.
type Events struct {
	ctx        context.Context
	operation  *contract.Operation
	writer     http.ResponseWriter
	controller *http.ResponseController
}

// Context carries the call. It ends when the caller disconnects, at the deadline of the call, or
// when the unit stops.
func (e *Events) Context() context.Context {
	return e.ctx
}

// Send writes one event with a JSON message. An event that is not in the contract, or whose message
// does not match it, is an error and is not sent.
func (e *Events) Send(name string, message any) error {
	data, err := json.Marshal(message, json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	if err := e.operation.CheckEvent(name, data); err != nil {
		return fmt.Errorf("event of %s: %w", e.operation.ID, err)
	}
	return e.write("event: " + name + "\ndata: " + string(data) + "\n\n")
}

// KeepAlive writes a comment that shows the stream is alive, for contracts without an event for it.
func (e *Events) KeepAlive() error {
	return e.write(": keep-alive\n\n")
}

// write sends a text at once.
func (e *Events) write(text string) error {
	if err := e.controller.SetWriteDeadline(time.Now().Add(eventTimeout)); err != nil {
		return fmt.Errorf("limit the time to send: %w", err)
	}
	if _, err := e.writer.Write([]byte(text)); err != nil {
		return fmt.Errorf("send event: %w", err)
	}
	return e.controller.Flush()
}

// stoppingKey is the key of the context that ends as soon as the unit is told to stop.
type stoppingKey struct{}

// stream runs the stream of an answer, for which process took a place.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, answer *Answer) error {
	defer func() { <-s.streams }()
	ctx, cancel := callctx.With(r.Context(), answer.call)
	defer cancel()
	if stopping, known := ctx.Value(stoppingKey{}).(context.Context); known {
		defer context.AfterFunc(stopping, cancel)()
	}
	controller := http.NewResponseController(w)
	if err := controller.SetReadDeadline(time.Time{}); err != nil {
		return fmt.Errorf("keep the stream open: %w", err)
	}
	w.Header().Set("Content-Type", answer.MediaType)
	w.WriteHeader(answer.Status)
	return answer.Stream(&Events{ctx: ctx, operation: answer.operation, writer: w, controller: controller})
}
