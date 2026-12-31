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
	// Alert is what K15 does with the code of a request that the unit answered: none, warning or page.
	// The error catalogue says it.
	Alert string
	// Agent is the agent whose request it was, empty for anybody else.
	Agent string
}

// Served reports a request that the unit answered.
func (r *Reporter) Served(step Step) {
	code, alert := step.result()
	taken := r.Timer("requests.duration", Operation, Caller, Code, Alert)
	taken.Record(step.Duration, step.Operation, step.Peer, code, alert)
	if step.Agent != "" && step.Code != "" {
		r.Refused(step.Agent, "", "", step.Code)
	}
	r.keep(step, servedKind, Caller)
}

// Refused counts what an agent wanted and did not get. A request that ends with an error is counted
// without the unit. A unit calls it for a refusal inside an answer, e.g. of a declared action, with the tool
// and the type of the action as far as it knows them.
func (r *Reporter) Refused(agent, tool, actionType, code string) {
	r.Counter("refusals", "{refusal}", Agent, Tool, ActionType, Code).Add(1, agent, tool, actionType, code)
}

// Called reports a request that the unit sent to another component. What K15 does with an error of the
// other one is up to that component.
func (r *Reporter) Called(step Step) {
	code, _ := step.result()
	r.Timer("calls.duration", Operation, Provider, Code).Record(step.Duration, step.Operation, step.Peer, code)
	r.keep(step, calledKind, Provider)
}

// result returns the code of a step and what K15 does with it. An error without a level is in no
// catalogue, so somebody has to look at it.
func (s Step) result() (code, alert string) {
	switch {
	case s.Code == "":
		return worked, "none"
	case s.Alert == "":
		return s.Code, "page"
	}
	return s.Code, s.Alert
}

// keep keeps a step for the collector.
func (r *Reporter) keep(step Step, kind int, peer Name) {
	if r == nil || step.Trace.ID == "" {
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
