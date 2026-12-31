// Tests of what an agent can do for somebody (K03 LLD 3.1, steps 4 and 5).

package decision

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
)

// mailbox is the mailbox of anna, as a task plan and K11 name it.
const mailbox = "graph:mailbox/self"

// manifest is that of the agent, and registered its place in the registry.
var (
	manifest   = wire.SHA256([]byte("manifest"))
	registered = facts.Registered{Kind: "agent", Subject: "entry-7", Area: "sales"}
)

// byAgent returns a call of K09 for a step of an agent that acts for anna, and lets K02 and K04 know all of
// it. The delegation and the token have the same scopes.
func (w *world) byAgent(kind string, scopes ...string) callctx.Call {
	call := callOf(anna)
	token := call.Token
	call.Purpose = "act-on-behalf"
	token.Actor = &callctx.Actor{Subject: agent, Runtime: wire.NewID()}
	token.Step = &callctx.Step{Plan: wire.NewID(), Number: 2, Attempt: 1}
	token.Delegation, token.Autonomy, token.Scope = wire.NewID(), "unattended", strings.Join(scopes, " ")
	w.acting = facts.Acting{
		Agent: &facts.Agent{
			ID: agent, State: "active", Areas: []string{"sales"}, Ceiling: "unattended", Entry: registered.Subject,
			Runtime: &facts.Runtime{Manifest: manifest},
		},
		Delegated: facts.Delegated{
			Delegation: &facts.Delegation{
				ID: token.Delegation, Agent: agent, Area: "sales", Scopes: scopes, Mode: "standing",
				Autonomy: "unattended", State: "active",
			},
			Step: &facts.Step{Open: true, Kind: kind, Action: "mail.send", Target: mailbox},
		},
	}
	w.admitted[registered] = facts.Admission{
		Admitted: true, Manifest: manifest, RiskClass: "limited", DataClasses: []string{"public", "internal"},
		Models: []string{"large-3"}, ActionTypes: []string{"mail.send"},
	}
	return call
}

// sending asks whether a mail may leave from the mailbox of anna.
func sending() Question {
	return Question{Action: "mail.send", Resources: []Resource{{Type: "Target", ID: mailbox, Attributes: map[string]any{
		"area": "sales", "data_class": "internal", "kind": "mailbox", "owner": string(anna),
	}}}}
}

func TestAgentActsWithinItsDelegation(t *testing.T) {
	for name, test := range map[string]struct {
		kind, scope, caller string
		question            Question
	}{
		"reads":        {"read", "read:knowledge", "k09", reading(document("doc-1"))},
		"uses a model": {"model_call", "read:model", "k10", models("internal", "large-3")},
		"sends a mail": {"write", "write:mailbox/self", "k11", sending()},
		// The assistant answers the agent and chooses the model itself.
		"lets the assistant read":        {"ask", "read:knowledge", "k09", reading(document("doc-1"))},
		"lets the assistant use a model": {"ask", "read:knowledge", "k10", models("internal", "small-1")},
	} {
		t.Run(name, func(t *testing.T) {
			world := newWorld(t)
			call := world.byAgent(test.kind, test.scope)
			call.Caller = test.caller
			world.admitted[facts.Registered{Kind: "model", Subject: "small-1", Area: "sales"}] = facts.Admission{
				Admitted: true, DataClasses: []string{"internal"},
			}
			decision := world.decide(call, test.question)
			if finding := decision.Findings[0]; !finding.Allowed {
				t.Errorf("finding %+v", finding)
			}
			if decision.Delegation != call.Token.Delegation {
				t.Error("the evidence does not name the delegation")
			}
			claimed := facts.Claims{
				Principal: anna, Delegation: call.Token.Delegation, Step: string(call.Token.Step.Plan) + "/2",
			}
			named := []facts.Instance{{Agent: agent, Runtime: call.Token.Actor.Runtime}}
			if !slices.Equal(world.named, named) || !slices.Equal(world.claimed, []facts.Claims{claimed}) {
				t.Errorf("K02 was asked about %+v and %+v", world.named, world.claimed)
			}
		})
	}
}

// missing takes away one thing that has to hold, and says how K03 calls that.
type missing struct {
	name   string
	change func(world *world, token *callctx.Token)
	reason Reason
}

func TestAgentIsStoppedByWhateverDoesNotHold(t *testing.T) {
	for _, test := range []missing{
		{"unknown", func(world *world, _ *callctx.Token) { world.acting.Agent = nil }, AgentUnknown},
		{"suspended", func(world *world, _ *callctx.Token) { world.acting.Agent.State = "suspended" }, AgentInactive},
		{"instance that does not run", func(world *world, _ *callctx.Token) {
			world.acting.Agent.Runtime = nil
		}, AgentInactive},
		{"cut off after the token", func(world *world, _ *callctx.Token) {
			world.acting.Agent.RevokedBefore = time.Now().Add(time.Second)
		}, AgentInactive},
		{"of another area", func(world *world, _ *callctx.Token) {
			world.acting.Agent.Areas = []string{"finance"}
		}, AgentOtherArea},
		{"without somebody who answers for it", func(world *world, _ *callctx.Token) {
			world.acting.Agent.Blocked = []string{"responsible_inactive"}
		}, "responsible_inactive"},
		{"personal instance of bob", func(world *world, _ *callctx.Token) {
			world.acting.Agent.Runtime.Person = bob
		}, DelegationMismatch},
		{"of a service account", func(world *world, _ *callctx.Token) {
			world.acting.Agent.Account = front
		}, DelegationMismatch},
		{"without a delegation", func(world *world, _ *callctx.Token) {
			world.acting.Delegation = nil
		}, DelegationUnknown},
		{"delegation not confirmed in time", func(world *world, _ *callctx.Token) {
			world.acting.Delegation.State = "review_overdue"
		}, ReviewOverdue},
		{"revoked delegation", func(world *world, _ *callctx.Token) {
			world.acting.Delegation.State = "revoked"
		}, DelegationInactive},
		{"delegation to another agent", func(world *world, _ *callctx.Token) {
			world.acting.Delegation.Agent = "a-01h2xcejqtf2nbrexx3vqjhp48"
		}, DelegationMismatch},
		{"delegation in another area", func(world *world, _ *callctx.Token) {
			world.acting.Delegation.Area = "finance"
		}, DelegationMismatch},
		{"more than the delegation covers", func(world *world, _ *callctx.Token) {
			world.acting.Delegation.Scopes = []string{"read:mailbox/self"}
		}, ScopeNotCovered},
		{"more than the token covers", func(_ *world, token *callctx.Token) {
			token.Scope = "read:mailbox/self"
		}, ScopeNotCovered},
		{"without a step", func(world *world, _ *callctx.Token) { world.acting.Step = nil }, StepMissing},
		{"step that has ended", func(world *world, _ *callctx.Token) { world.acting.Step.Open = false }, StepMissing},
		{"step about something else", func(world *world, _ *callctx.Token) {
			world.acting.Step.Kind = "model_call"
		}, StepMismatch},
		{"not registered", func(world *world, _ *callctx.Token) { world.acting.Agent.Entry = "" }, AgentNotAdmitted},
		{"not admitted", func(world *world, _ *callctx.Token) {
			delete(world.admitted, registered)
		}, AgentNotAdmitted},
		{"another version than the admitted one", func(world *world, _ *callctx.Token) {
			world.acting.Agent.Runtime.Manifest = wire.SHA256([]byte("draft"))
		}, AgentNotAdmitted},
		{"data class without an admission", func(world *world, _ *callctx.Token) {
			admission := world.admitted[registered]
			admission.DataClasses = []string{"public"}
			world.admitted[registered] = admission
		}, AgentNotAdmitted},
	} {
		t.Run(test.name, func(t *testing.T) {
			world := newWorld(t)
			call := world.byAgent("read", "read:knowledge")
			test.change(world, call.Token)
			finding := world.decide(call, reading(document("doc-1"))).Findings[0]
			step := StepDelegation
			if test.reason == AgentNotAdmitted {
				step = StepAdmission
			}
			if finding.Allowed || finding.Step != step || finding.Reason != test.reason {
				t.Errorf("finding %+v, expected step %d with %s", finding, step, test.reason)
			}
			if len(world.recorded) != 1 {
				t.Errorf("the denial is not in the evidence: %+v", world.recorded)
			}
		})
	}
}

// The limits of the admission are about what the agent uses itself.
func TestAgentUsesOnlyWhatItsAdmissionNames(t *testing.T) {
	world := newWorld(t)
	call := world.byAgent("model_call", "read:model")
	admission := world.admitted[registered]
	admission.Models, admission.ActionTypes = []string{"small-1"}, []string{"calendar.write"}
	world.admitted[registered] = admission
	decision := world.decide(call, models("internal", "large-3"))
	if finding := decision.Findings[0]; finding.Reason != AgentNotAdmitted {
		t.Errorf("model: %+v", finding)
	}
	call = world.byAgent("write", "write:mailbox/self")
	admission.Models = []string{"large-3"}
	world.admitted[registered] = admission
	if finding := world.decide(call, sending()).Findings[0]; finding.Reason != AgentNotAdmitted {
		t.Errorf("action type: %+v", finding)
	}
}

// Before K02 signs a plan it asks about its steps, and none of them exists yet.
func TestPlanIsCheckedBeforeItsStepsExist(t *testing.T) {
	world := newWorld(t)
	call := world.byAgent("read", "read:knowledge")
	call.Caller, world.acting.Step = "k02", nil
	if finding := world.decide(call, reading(document("doc-1"))).Findings[0]; !finding.Allowed {
		t.Errorf("finding %+v", finding)
	}
	if world.claimed[0].Step != "" {
		t.Errorf("K03 asked back for the step %s", world.claimed[0].Step)
	}
}

func TestComponentBetweenIsNoAgent(t *testing.T) {
	world := newWorld(t, oneRule(t, `forbid (principal, action, resource is Mycelvion::Document)
		when { context has intermediary && context.intermediary == "s-k01-mcp" && resource.data_class == "public" };`))
	call := callOf(anna)
	call.Token.Actor = &callctx.Actor{Subject: "s-k01-mcp"}
	open, internal := document("doc-1"), document("doc-2")
	open.Attributes["data_class"] = "public"
	findings := world.decide(call, reading(open, internal)).Findings
	if !slices.Equal(findings[0].Rules, []string{"sales.one"}) || !findings[1].Allowed {
		t.Errorf("findings %+v", findings)
	}
	if len(world.named) != 0 {
		t.Errorf("K02 was asked about the agent %+v", world.named)
	}
}

func TestAutonomyIsTheLowestOfAll(t *testing.T) {
	for name, change := range map[string]func(world *world, token *callctx.Token){
		"delegation": func(world *world, _ *callctx.Token) { world.acting.Delegation.Autonomy = "assist" },
		"agent":      func(world *world, _ *callctx.Token) { world.acting.Agent.Ceiling = "assist" },
		"token":      func(_ *world, token *callctx.Token) { token.Autonomy = "assist" },
		"admission": func(world *world, _ *callctx.Token) {
			admission := world.admitted[registered]
			admission.Ceiling = "assist"
			world.admitted[registered] = admission
		},
		"a word nobody knows": func(world *world, _ *callctx.Token) { world.acting.Agent.Ceiling = "free" },
	} {
		world := newWorld(t)
		call := world.byAgent("write", "write:mailbox/self")
		call.Caller = "k11"
		change(world, call.Token)
		finding := world.decide(call, sending()).Findings[0]
		if !slices.Equal(finding.Rules, []string{"baseline.execute.assist"}) {
			t.Errorf("%s: %+v", name, finding)
		}
	}
}

// What the rules know about an agent comes from K02 and K04, and none of it from the caller.
func TestRulesSeeWhoActs(t *testing.T) {
	world := newWorld(t, oneRule(t, `forbid (principal is Mycelvion::Person, action, resource)
		when { context has agent && context.agent.risk_class == "limited" && context.agent.state == "active" &&
		       context.agent.autonomy_ceiling == "supervised" && context.agent has person &&
		       context.agent.person == principal && context has delegation && context.delegation.mode == "standing" &&
		       context.delegation.autonomy == "unattended" && context.autonomy == "supervised" };`))
	call := world.byAgent("read", "read:knowledge")
	world.acting.Agent.Ceiling, world.acting.Agent.Runtime.Person = "supervised", anna
	finding := world.decide(call, reading(document("doc-1"))).Findings[0]
	if !slices.Equal(finding.Rules, []string{"sales.one"}) {
		t.Errorf("finding %+v", finding)
	}
}
