// Tests of the steps of agents.

package steps

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	agent  = wire.Pseudonym("a-01h2xcejqtf2nbrexx3vqjhp44")
	person = wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp42")
	target = "k10:answer/internal/default"
)

// used remembers tokens.
type used map[wire.ID]bool

func (u used) Use(_ context.Context, id wire.ID, _ time.Time) (bool, error) {
	if u == nil {
		return false, errors.New("the database is away")
	}
	first := !u[id]
	u[id] = true
	return first, nil
}

// call returns the call of a component with the token of an agent, which the actor has got.
func call(caller string, actor *callctx.Actor, step callctx.Step) callctx.Call {
	step.Plan, step.Number, step.Attempt = wire.NewID(), 3, 1
	return callctx.Call{Caller: caller, Token: &callctx.Token{
		Subject: person, Actor: actor, Step: &step, ID: wire.NewID(), Expires: time.Now().Add(time.Minute).Unix(),
	}}
}

func TestACallHasToBeTheStep(t *testing.T) {
	itself := &callctx.Actor{Subject: agent}
	through := func(component wire.Pseudonym) *callctx.Actor {
		return &callctx.Actor{Subject: component, Actor: itself}
	}
	for _, test := range []struct {
		name string
		call callctx.Call
		fits bool
		// entry is the result and the reason of t.step, if there is one.
		entry string
	}{
		{"the step of the agent", call("k06-proxy", itself, callctx.Step{Target: target}), true, "done "},
		{"another data class", call("k06-proxy", itself, callctx.Step{Target: "k10:answer/public/default"}), false,
			"refused step_mismatch"},
		{"a step without a target", call("k06-proxy", itself, callctx.Step{}), false, "refused step_mismatch"},
		{"a step for another component", call("k09", itself, callctx.Step{Target: "k09:search"}), false,
			"refused step_mismatch"},
		{"a component in between", call("k09", through("s-k09"), callctx.Step{Target: target}), false,
			"refused step_mismatch"},
		{"the assistant for its step", call("k05", through("s-k05"),
			callctx.Step{Target: "k05:conversation/new", Derived: 2}), true, ""},
		{"somebody else with the token of the assistant", call("k09", through("s-k05"),
			callctx.Step{Target: "k05:conversation/new", Derived: 2}), false, ""},
		{"the assistant for the step of another one", call("k05", through("s-k05"),
			callctx.Step{Target: target, Derived: 2}), false, ""},
	} {
		step := Of(test.call, target)
		goesOn, err := step.Begin(t.Context(), used{})
		if err != nil || goesOn != test.fits {
			t.Errorf("%s: goes on %t, %v", test.name, goesOn, err)
		}
		entry := step.End(nil)
		if entry == nil && test.entry == "" {
			continue
		}
		if entry == nil || entry.Result+" "+entry.Reason != test.entry || entry.Number != 3 ||
			entry.Token != test.call.Token.ID {
			t.Errorf("%s: %+v", test.name, entry)
		}
	}
}

func TestATokenCountsOnce(t *testing.T) {
	tokens := used{}
	again := call("k06-proxy", &callctx.Actor{Subject: agent}, callctx.Step{Target: target})
	for _, expected := range []string{"", "token_consumed", "token_consumed"} {
		step := Of(again, target)
		if goesOn, err := step.Begin(t.Context(), tokens); err != nil || goesOn != (expected == "") {
			t.Errorf("goes on %t, %v", goesOn, err)
		}
		if entry := step.End(nil); entry.Reason != expected {
			t.Errorf("entry %+v", entry)
		}
	}
	// Whoever cannot find out whether a token was used does not use it.
	step := Of(again, target)
	if goesOn, err := step.Begin(t.Context(), used(nil)); goesOn || err == nil || step.End(nil) != nil {
		t.Errorf("goes on %t, %v", goesOn, err)
	}
}

func TestACallOfAPersonIsNoStep(t *testing.T) {
	step := Of(callctx.Call{Caller: "k05", Token: &callctx.Token{Subject: person}}, target)
	if goesOn, err := step.Begin(t.Context(), nil); !goesOn || err != nil || step.End(nil) != nil {
		t.Errorf("goes on %t, %v", goesOn, err)
	}
}

// Only a step that has failed can be tried again.
func TestTheEndOfACallIsTheResultOfTheStep(t *testing.T) {
	problems := problem.Shared("k10")
	for reason, expected := range map[string]string{
		"forbidden.denied": "refused not_executed", "halted.halt": "failed halted",
		"unavailable.deadline": "failed timeout", "unavailable.provider": "failed target_error",
		"invalid.request": "failed target_error", "internal.unexpected": "failed internal",
	} {
		if result, why := outcome(problems.New(reason)); result+" "+why != expected {
			t.Errorf("%s is %s %s", reason, result, why)
		}
	}
	left := problems.New("internal.unexpected", problem.WithCause(context.Canceled))
	silent := problems.New("unavailable.provider")
	silent.Origin = &problem.Origin{Code: "k10.unavailable.provider_timeout"}
	for _, failure := range []*problem.Problem{left, silent} {
		if result, why := outcome(failure); result+" "+why != "failed timeout" {
			t.Errorf("%s from %s is %s %s", failure.Code, failure.First().Code, result, why)
		}
	}
}
