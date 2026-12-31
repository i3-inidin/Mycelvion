// Calls to providers for the gateway (k10.provider.v1). The answer of a model lasts much longer than
// its beginning, so a call has a context of its own: first the request holds it, then the stream.

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k10-adapter/src/domain/calls"
)

const (
	// CallsAtATime bounds the calls that the unit carries out at a time.
	CallsAtATime = 256
	// signPause is the time between two signs of life while a provider is silent (K10 LLD 2.2).
	signPause = 5 * time.Second
)

// carrier answers for k10.provider.v1.
type carrier struct {
	caller *calls.Caller
	gate   server.Gate
	places chan struct{}
}

// textEvent is the event delta.
type textEvent struct {
	Text string `json:"text"`
}

// Calls returns the operations of k10.provider.v1. A halt that the gate reports ends running calls.
func Calls(caller *calls.Caller, gate server.Gate) server.Handlers {
	made := &carrier{caller, gate, make(chan struct{}, CallsAtATime)}
	return server.Handlers{
		"generateAt": made.generate, "embedAt": inOnePiece(made, caller.Embed),
		"rerankAt": inOnePiece(made, caller.Rerank),
	}
}

// generate opens a call for text. The stream begins only when the provider has accepted the call.
func (c *carrier) generate(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var call calls.Generation
	if err := request.Decode(&call); err != nil {
		return nil, err
	}
	running, end, err := c.start(ctx, request.Call)
	if err != nil {
		return nil, err
	}
	part := bind(ctx, end)
	answer, err := c.caller.Open(running, call)
	part()
	if err != nil {
		end(nil)
		return nil, err
	}
	return server.Stream(func(events *server.Events) error {
		defer end(nil)
		defer bind(events.Context(), end)()
		events.StayAlive(signPause)
		how, err := answer.Read(running, func(next calls.Part) error {
			if next.ToolCall != nil {
				return events.Send("tool_call", next.ToolCall)
			}
			return events.Send("delta", textEvent{next.Text})
		})
		if err != nil {
			return err
		}
		return events.Send("done", how)
	}), nil
}

// inOnePiece returns the handler for calls whose answer comes in one piece.
func inOnePiece[Call, Read any](c *carrier, work func(context.Context, Call) (Read, error)) server.Handler {
	return func(ctx context.Context, request *server.Request) (*server.Answer, error) {
		var call Call
		if err := request.Decode(&call); err != nil {
			return nil, err
		}
		running, end, err := c.start(ctx, request.Call)
		if err != nil {
			return nil, err
		}
		defer end(nil)
		defer bind(ctx, end)()
		read, err := work(running, call)
		if err != nil {
			return nil, err
		}
		return server.JSON(http.StatusOK, read), nil
	}
}

// start takes a place for a call and returns its context. That ends at the deadline of the caller,
// after the longest time of a call, with a halt, or when the returned function is called; then the
// place is free again, whatever became of the stream.
func (c *carrier) start(
	ctx context.Context, call callctx.Call,
) (context.Context, context.CancelCauseFunc, error) {
	select {
	case c.places <- struct{}{}:
	default:
		return nil, nil, c.caller.Catalogue.New("unavailable.overloaded")
	}
	lasting, end := context.WithCancelCause(context.WithoutCancel(ctx))
	open, endGate := server.WhileOpen(lasting, c.gate, call)
	inTime, endDeadline := callctx.With(open, call)
	running, endLimit := calls.Limited(inTime)
	context.AfterFunc(running, func() {
		endLimit()
		endDeadline()
		endGate()
		<-c.places
	})
	return running, end, nil
}

// bind ends a call together with another context, for the same reason. The returned function parts the
// two again.
func bind(to context.Context, end context.CancelCauseFunc) (part func() bool) {
	return context.AfterFunc(to, func() { end(context.Cause(to)) })
}
