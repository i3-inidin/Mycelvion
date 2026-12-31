// Server-Sent Events: a stream of JSON messages with keep-alives, ended by the caller, the unit, a
// halt or a failure.

package server

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

const (
	// eventTimeout is how long a caller may take to accept one event.
	eventTimeout = 10 * time.Second
	// gateInterval is the time between two looks at the gate while something runs. A halt takes
	// effect within two seconds (K14 LLD 3.1).
	gateInterval = time.Second
)

// place is the place of one request among the streams that a unit has at a time.
type place struct {
	streams chan struct{}
	full    func() *problem.Problem
	taken   bool
}

// TakeStream takes the place of the stream that a handler is going to return. A handler calls it before
// it does what cannot be undone: otherwise the place is taken at its end, and then there may be none.
func (r *Request) TakeStream() error {
	if failure := r.place.take(); failure != nil {
		return failure
	}
	return nil
}

// take takes the place, once.
func (p *place) take() *problem.Problem {
	if p.taken {
		return nil
	}
	select {
	case p.streams <- struct{}{}:
		p.taken = true
		return nil
	default:
		return p.full()
	}
}

// giveBack frees the place of a request that has got no stream.
func (p *place) giveBack() {
	if p.taken {
		<-p.streams
	}
}

// Events writes to one stream. Several goroutines may use it at a time.
type Events struct {
	ctx       context.Context
	operation *contract.Operation

	mu         sync.Mutex
	writer     http.ResponseWriter
	controller *http.ResponseController

	// working ends when the stream function has returned; signs are the comments of StayAlive.
	working context.Context
	signs   sync.WaitGroup
}

// Context carries the call. It ends when the caller disconnects, at the deadline of the call, when
// the unit stops, or when a halt covers the call; then the problem of the halt is its cause.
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

// StayAlive writes such a comment after every pause until the stream function returns, so that the
// caller can tell a stream without news from a lost connection.
func (e *Events) StayAlive(pause time.Duration) {
	e.signs.Go(func() {
		ticker := time.NewTicker(pause)
		defer ticker.Stop()
		for {
			select {
			case <-e.working.Done():
				return
			case <-ticker.C:
				// The next event meets the same error, and a caller that has left ends the context.
				_ = e.KeepAlive()
			}
		}
	})
}

// write sends a text at once.
func (e *Events) write(text string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.controller.SetWriteDeadline(time.Now().Add(eventTimeout)); err != nil {
		return fmt.Errorf("limit the time to send: %w", err)
	}
	if _, err := e.writer.Write([]byte(text)); err != nil {
		return fmt.Errorf("send event: %w", err)
	}
	return e.controller.Flush()
}

// WhileOpen returns a context that ends when the gate closes for a call, with the problem of the gate
// as its cause. It is for work that takes longer than a request normally does: a stream has it
// already, any other handler asks for it. The gate may be nil. The returned function must be called
// when the work is done.
func WhileOpen(ctx context.Context, gate Gate, call callctx.Call) (context.Context, context.CancelFunc) {
	ctx, end := context.WithCancelCause(ctx)
	if gate != nil {
		go watch(ctx, gate, call, end)
	}
	return ctx, func() { end(nil) }
}

// watch asks the gate until it is closed or the work is done.
func watch(ctx context.Context, gate Gate, call callctx.Call, end context.CancelCauseFunc) {
	ticker := time.NewTicker(gateInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if closed := gate.Check(call); closed != nil {
				end(closed)
				return
			}
		}
	}
}

// stoppingKey is the key of the context that ends as soon as the unit is told to stop.
type stoppingKey struct{}

// stream runs the stream of an answer, which has a place. It returns the problem with
// which the stream ended, if there is one, and what could not be sent. A caller that has left gets
// nothing any more, so what the stream says then is no failure.
func (s *Server) stream(
	w http.ResponseWriter, r *http.Request, answer *Answer, record *Record,
) (*problem.Problem, error) {
	defer func() { <-s.streams }()
	running, end := WhileOpen(r.Context(), answer.gate, answer.call)
	defer end()
	if stopping, known := running.Value(stoppingKey{}).(context.Context); known {
		defer context.AfterFunc(stopping, end)()
	}
	ctx, cancel := callctx.With(running, answer.call)
	defer cancel()
	controller := http.NewResponseController(w)
	if err := controller.SetReadDeadline(time.Time{}); err != nil {
		return nil, fmt.Errorf("keep the stream open: %w", err)
	}
	w.Header().Set("Content-Type", answer.MediaType)
	w.WriteHeader(answer.Status)
	working, done := context.WithCancel(ctx)
	events := &Events{ctx: ctx, operation: answer.operation, writer: w, controller: controller, working: working}
	err := s.protected(answer.operation, func() error { return answer.Stream(events) })
	done()
	events.signs.Wait()
	if err == nil || r.Context().Err() != nil {
		return nil, err
	}
	failure := s.recordRefusal(r.Context(), record, s.ending(ctx, err))
	if _, declared := answer.operation.Events[problem.Event]; !declared {
		return failure, nil
	}
	return failure, events.Send(problem.Event, s.lastWord(*record, failure))
}

// lastWord returns the message of the event error: the problem, or as much of it as the form of the
// operation tells its callers.
func (s *Server) lastWord(record Record, failure *problem.Problem) any {
	if own := s.inOwnForm(record, failure); own != nil && own.MediaType == problem.ContentType {
		return jsontext.Value(own.encoded)
	}
	return failure
}
