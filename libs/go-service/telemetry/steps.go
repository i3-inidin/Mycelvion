// The steps of a run: requests a unit answered and requests it sent. Each is measured, and together
// they show the way of a run through the components.

package telemetry

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
)

// worked is the code of a step without an error.
const worked = "ok"

// Step is one request as the unit saw it that answered or sent it.
type Step struct {
	Operation string
	// Peer is the workload on the other side; empty for an anonymous caller.
	Peer string
	Run  string
	// Trace names the step itself and the one that led to it. Without a trace the step is only measured.
	Trace   callctx.Trace
	Started time.Time
	// Duration is the time until the answer was there. For a stream that is its beginning.
	Duration time.Duration
	// Code is the error code, empty when it worked, and Origin that of the first cause.
	Code, Origin string
}

// Served reports a request that the unit answered.
func (r *Reporter) Served(step Step) {
	r.step(step, servedKind, r.Timer("requests.duration", Operation, Caller, Code), Caller)
}

// Called reports a request that the unit sent to another component.
func (r *Reporter) Called(step Step) {
	r.step(step, calledKind, r.Timer("calls.duration", Operation, Provider, Code), Provider)
}

// step measures a step and keeps it for the collector.
func (r *Reporter) step(step Step, kind int, taken Timer, peer Name) {
	if r == nil {
		return
	}
	code := step.Code
	if code == "" {
		code = worked
	}
	taken.Record(step.Duration, step.Operation, step.Peer, code)
	if step.Trace.ID == "" {
		return
	}
	kept := span{
		Trace: step.Trace.ID, ID: step.Trace.Span, Parent: step.Trace.Parent, Name: step.Operation, Kind: kind,
		Started: nanoseconds(step.Started), Ended: nanoseconds(step.Started.Add(step.Duration)),
		Attributes: []attribute{{string(Run), text(step.Run)}, {string(peer), text(step.Peer)}},
	}
	if step.Code != "" {
		kept.Status = status{State: failedState, Reason: step.Code}
		kept.Attributes = append(kept.Attributes, attribute{string(Code), text(step.Code)})
	}
	if step.Origin != "" {
		kept.Attributes = append(kept.Attributes, attribute{string(Origin), text(step.Origin)})
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !permitted([]string{step.Operation, step.Peer, step.Run, step.Code, step.Origin}) || !r.steps.add(kept) {
		r.lose("step", 1)
		return
	}
	r.hurry(len(r.steps.entries))
}
