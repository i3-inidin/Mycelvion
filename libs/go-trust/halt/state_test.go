// Tests of which call a halt covers, and of the age of the state (K14 LLD 2 and 3.1).

package halt

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

const (
	person  = "p-01h2xcejqtf2nbrexx3vqjhp41"
	agent   = "a-01h2xcejqtf2nbrexx3vqjhp41"
	jti     = "0198c5a0-0000-7000-8000-000000000001"
	runID   = "0198c5a0-0000-7000-8000-000000000002"
	otherID = "0198c5a0-0000-7000-8000-000000000003"
)

// agentCall is a call of an agent for a person, through a component as intermediary.
func agentCall() callctx.Call {
	return callctx.Call{Caller: "k09", Purpose: "operations", Run: runID, Token: &callctx.Token{
		Subject: person, Area: "finance", ID: jti,
		Actor: &callctx.Actor{Subject: "s-k05", Actor: &callctx.Actor{Subject: agent}},
	}}
}

func TestHaltCoversWhatItNames(t *testing.T) {
	system := callctx.Call{Caller: "k09", Purpose: "operations", Run: otherID}
	mail := Use{Tool, "mail"}
	for _, each := range []struct {
		halt          Halt
		agent, system bool
	}{
		{Halt{Scope: Installation}, true, true},
		{Halt{Scope: System, Target: "crm"}, true, true},
		{Halt{Scope: Area, Target: "finance"}, true, false},
		{Halt{Scope: Area, Target: "sales"}, false, false},
		{Halt{Scope: Agent, Target: agent}, true, false},
		{Halt{Scope: Agent, Target: person}, false, false},
		{Halt{Scope: Token, Target: jti}, true, false},
		{Halt{Scope: Token, Target: otherID}, false, false},
		{Halt{Scope: Task, Target: runID}, true, false},
		{Halt{Scope: Tool, Target: "mail"}, true, true},
		{Halt{Scope: Tool, Target: "calendar"}, false, false},
		{Halt{Scope: ActionType, Target: "mail"}, false, false},
	} {
		if got := each.halt.covers(agentCall(), []Use{mail}); got != each.agent {
			t.Errorf("%s %s covers the agent's call: %t", each.halt.Scope, each.halt.Target, got)
		}
		if got := each.halt.covers(system, []Use{mail}); got != each.system {
			t.Errorf("%s %s covers a call without a token: %t", each.halt.Scope, each.halt.Target, got)
		}
	}
}

func TestEffectDependsOnThePhase(t *testing.T) {
	for _, each := range []struct {
		effect, state    string
		reading, actions bool
	}{
		{Stop, Active, true, true},
		{ReadOnly, Active, false, true},
		{Stop, Observation, false, true},
		{ReadOnly, Observation, false, true},
		{Stop, "pending", false, false},
		{Stop, "released", false, false},
	} {
		halt := Halt{Effect: each.effect, State: each.state}
		if got := halt.applies(false); got != each.reading {
			t.Errorf("%s in phase %s stops reading: %t", each.effect, each.state, got)
		}
		if got := halt.applies(true); got != each.actions {
			t.Errorf("%s in phase %s stops actions: %t", each.effect, each.state, got)
		}
	}
}

// followerAt returns a follower whose clock the test moves.
func followerAt(t *testing.T, now *time.Time) *Follower {
	t.Helper()
	const reasons = `{"contract":"k09.errors.v1","version":"0.1.0","errors":[
	 {"code":"halted.halt","status":503,"title":"Halted","reaction":"halt","person_message":"paused",
	  "admin_message":"x","alert":"none"},
	 {"code":"halted.halt_state","status":503,"title":"Halted","reaction":"halt","person_message":"paused",
	  "admin_message":"x","alert":"page"},
	 {"code":"internal.unexpected","status":500,"title":"Unexpected","reaction":"abort",
	  "person_message":"being_looked_at","admin_message":"x","alert":"page"}]}`
	follower := NewFollower(nil, problem.MustLoad("k09", []byte(reasons)), false, slog.New(slog.DiscardHandler))
	follower.now = func() time.Time { return *now }
	return follower
}

func TestOldStateHaltsEverything(t *testing.T) {
	now := time.Now()
	follower := followerAt(t, &now)
	expect := func(when, code string) {
		t.Helper()
		got := ""
		if halted := follower.Check(agentCall()); halted != nil {
			got = halted.Code
		}
		if got != code {
			t.Errorf("%s the call gets %q", when, got)
		}
	}
	expect("before the first state", "k09.halted.halt_state")
	if err := follower.confirm(1); err == nil {
		t.Error("a keep-alive replaces the first state")
	}
	if err := follower.accept(State{Version: 4}); err != nil {
		t.Fatal(err)
	}
	expect("with a state", "")
	now = now.Add(29 * time.Second)
	expect("after 29 seconds", "")
	now = now.Add(time.Second)
	expect("after 30 seconds", "k09.halted.halt_state")
	if err := follower.confirm(4); err != nil {
		t.Fatal(err)
	}
	expect("after a keep-alive", "")
}

func TestLaggingNodeIsNoConfirmation(t *testing.T) {
	now := time.Now()
	follower := followerAt(t, &now)
	halt := Halt{ID: otherID, Scope: Agent, Target: agent, Effect: Stop, State: Active}
	if err := follower.accept(State{Version: 4, Halts: []Halt{halt}}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(20 * time.Second)
	for name, err := range map[string]error{
		"older state": follower.accept(State{Version: 3}), "older keep-alive": follower.confirm(3),
		"newer keep-alive": follower.confirm(5),
	} {
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	halted := follower.Check(agentCall())
	if halted == nil || halted.Code != "k09.halted.halt" || !strings.Contains(halted.Error(), otherID) {
		t.Errorf("the halt is gone: %v", halted)
	}
	now = now.Add(10 * time.Second)
	if halted := follower.Check(agentCall()); halted == nil || halted.Code != "k09.halted.halt_state" {
		t.Errorf("answers of a lagging node kept the state current: %v", halted)
	}
}
