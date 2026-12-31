// Tests of calls that a provider has got when the evidence chain takes nothing more for them (I-03).

package main

import (
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/calls"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/steps"
)

// refusal lets somebody ask a question and returns the error that they get instead of an answer.
func (c *caller) refusal() *problem.Problem {
	c.stage.t.Helper()
	call := callctx.NewCall("operations")
	call.Token = c.token
	ctx, cancel := callctx.With(c.stage.t.Context(), call)
	defer cancel()
	_, err := c.calls.Call(ctx, "generate", client.Input{Body: question("internal", nil)}, nil)
	received, answered := client.Received(err)
	if !answered {
		c.stage.t.Fatalf("no error of K10, but %v", err)
	}
	return received
}

// unproven checks that the error of a call says that a provider has got it, and names the entry that proves
// it. The entry has the person.
func (s *stage) unproven(failure *problem.Problem, before trusttest.Entry) {
	s.t.Helper()
	began := decode[calls.Entry](s.t, before.Fields)
	if failure.Code != "k10.halted.call_unproven" || failure.Evidence == nil {
		s.t.Fatalf("the caller gets %+v", failure)
	}
	if began.Result != "sent" || began.Model != "home" || before.Principal != employee || before.Area != area {
		s.t.Errorf("before the call %+v, %+v", before, began)
	}
	if booked := s.purse.only(); booked.State != "committed" {
		s.t.Errorf("the model has worked, but K16 has %+v", booked)
	}
}

// The provider has the data, and the person has no access any more. The chain has both ends of the call, the
// second one without the person, and nobody gets the answer.
func TestAPersonIsSuspendedWhileAModelWorks(t *testing.T) {
	for name, ask := range map[string]func(stage *stage) *problem.Problem{
		"as a whole": func(stage *stage) *problem.Problem { return stage.as("k05", employee).refusal() },
		"for the step of an agent": func(stage *stage) *problem.Problem {
			return stage.step("k06-proxy", callctx.Step{Target: homeStep}, "").refusal()
		},
	} {
		t.Run(name, func(t *testing.T) {
			stage := start(t)
			stage.stock()
			stage.outlet.meanwhile(func() { stage.Issuer.Revoke("principal", string(employee)) })
			failure := ask(stage)
			before, end := stage.only()
			stage.unproven(failure, before)
			if origin := failure.First().Code; origin != "k13.forbidden.identity" {
				t.Errorf("the origin is %s", origin)
			}
			fields := decode[calls.Entry](t, end.Fields)
			if fields.Result != "complete" || fields.RefersTo != failure.Evidence.Form() || fields.Output == "" {
				t.Errorf("the end %+v, the error names %s", fields, failure.Evidence.Form())
			}
			if end.Principal != "" || end.Area != "" || end.Run != before.Run {
				t.Errorf("the end %+v of %+v", end, before)
			}
			for _, step := range stage.Chain.Entries("t.step") {
				result := decode[steps.Entry](t, step.Fields)
				if result.Result != "failed" || result.Reason != "halted" || step.Principal != "" {
					t.Errorf("the step %+v, %+v", step, result)
				}
			}
		})
	}
}

// A stream says at its end that it is no answer.
func TestAPersonIsSuspendedDuringAStream(t *testing.T) {
	stage := start(t)
	stage.stock()
	stage.outlet.meanwhile(func() { stage.Issuer.Revoke("principal", string(employee)) })
	got := stage.listen(t.Context(), question("internal", nil), nil)
	if got.end != nil || got.code != "k10.halted.call_unproven" || len(got.parts) != 2 {
		t.Errorf("the stream has %+v", got)
	}
	if ends := stage.called(); len(ends) != 1 || ends[0].Result != "complete" || ends[0].RefersTo == "" {
		t.Errorf("ends %+v", ends)
	}
}

// When K13 itself is away at the end, only the entry from before the call remains, and the error names it.
func TestTheChainFailsWhileAModelWorks(t *testing.T) {
	stage := start(t)
	stage.stock()
	stage.outlet.meanwhile(func() { stage.Chain.Fail("halted.provider") })
	failure := stage.as("k05", employee).refusal()
	written := stage.Chain.Entries("f.model")
	if len(written) != 1 {
		t.Fatalf("entries %+v", written)
	}
	stage.unproven(failure, written[0])
	if origin := failure.First().Code; origin != "k13.halted.provider" {
		t.Errorf("the origin is %s", origin)
	}
}
