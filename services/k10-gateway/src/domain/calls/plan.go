// Who wants what, and which models may take it (K10 LLD 3.1 to 3.3).

package calls

import (
	"context"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/steps"
)

// Call is what somebody wants from a model.
type Call struct {
	routing.Call
	// Prompt stands for what the caller sent.
	Prompt wire.Hash
	// Step is the step of an agent that the call carries out; that of a person has none.
	Step *steps.Step
	// Until is when the token behind the call expires. Nothing can be proven for its person after it.
	Until time.Time
}

// Plan is a call with the models that may take it.
type Plan struct {
	call  Call
	route routing.Route
}

// Plan uses the token of a step and chooses the models for a call. If none may or can take it, that is
// proven before the caller learns it.
func (e *Engine) Plan(ctx context.Context, call Call) (*Plan, error) {
	plan := &Plan{call: call}
	err := e.choose(ctx, plan)
	run := e.start(plan)
	if err != nil {
		run.failure = run.why(ctx, err)
		_, err = run.finish(ctx)
		return nil, err
	}
	if len(plan.route.Candidates) == 0 {
		return nil, run.refuse(ctx, plan.route.Refusal())
	}
	return plan, nil
}

// choose finds out whether the call may go on, and with which models.
func (e *Engine) choose(ctx context.Context, plan *Plan) error {
	goesOn, err := plan.call.Step.Begin(ctx, e.Steps)
	if err != nil {
		return err
	}
	if !goesOn {
		return e.Problems.New("forbidden.step")
	}
	view, err := e.Catalogue.Read(ctx, plan.call.Area)
	if err != nil {
		return err
	}
	plan.route, err = e.Router.Route(ctx, view, plan.call.Call)
	return err
}
