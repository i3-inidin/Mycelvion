// Tests of the fixed order: every step can end a decision, and only the first that does counts.

package decision

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
)

func TestPersonMayReadWhatTheirGroupMayRead(t *testing.T) {
	world := newWorld(t)
	decision := world.decide(callOf(anna), reading(document("doc-1")))
	finding := decision.Findings[0]
	if !finding.Allowed || !slices.Equal(finding.Rules, []string{"default.read.source-rights-groups"}) {
		t.Errorf("finding %+v", finding)
	}
	if decision.Evidence != proof || decision.ID == "" || decision.PolicyVersion == "" {
		t.Errorf("decision %+v", decision)
	}
	if len(world.recorded) != 1 || world.recorded[0].ID != decision.ID {
		t.Errorf("recorded %+v", world.recorded)
	}
}

func TestEveryStepCanDeny(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(world *world, call *callctx.Call, question *Question)
		step   Step
		reason Reason
	}{
		{"unknown purpose", func(_ *world, call *callctx.Call, _ *Question) {
			call.Purpose = "curiosity"
		}, StepContext, PurposeUnknown},
		{"purpose of a component", func(_ *world, call *callctx.Call, _ *Question) {
			call.Purpose = "system.catalogues"
		}, StepContext, PurposeUnknown},
		{"unknown action", func(_ *world, _ *callctx.Call, question *Question) {
			question.Action = "browse"
		}, StepContext, ActionUnknown},
		{"group of actions", func(_ *world, _ *callctx.Call, question *Question) {
			question.Action = "execute"
		}, StepContext, ActionUnknown},
		{"action for other resources", func(_ *world, _ *callctx.Call, question *Question) {
			question.Action = "payment.create"
		}, StepContext, ActionNotApplicable},
		{"agent as the principal", func(_ *world, call *callctx.Call, _ *Question) {
			call.Token.Subject = agent
		}, StepContext, ActionNotApplicable},
		{"unknown person", func(world *world, _ *callctx.Call, _ *Question) {
			delete(world.people, anna)
		}, StepPrincipal, PrincipalUnknown},
		{"suspended person", func(world *world, _ *callctx.Call, _ *Question) {
			world.people[anna].State = "suspended"
		}, StepPrincipal, PrincipalInactive},
		{"sign-in before a cut-off", func(world *world, _ *callctx.Call, _ *Question) {
			world.people[anna].RevokedBefore = time.Now().Add(-30 * time.Second)
		}, StepPrincipal, PrincipalRevoked},
		{"external requester without a front agent", func(_ *world, call *callctx.Call, _ *Question) {
			call.Token.Requester = "x-1"
		}, StepPrincipal, RequesterNotFront},
		{"agent for a person", func(_ *world, call *callctx.Call, _ *Question) {
			call.Token.Actor = &callctx.Actor{Subject: agent}
		}, StepDelegation, AgentsClosed},
		{"somebody between person and call", func(_ *world, call *callctx.Call, _ *Question) {
			call.Token.Actor = &callctx.Actor{Subject: "s-k07"}
		}, StepDelegation, AgentsClosed},
		{"service account", func(world *world, call *callctx.Call, _ *Question) {
			call.Token.Subject = front
			world.people[front] = &facts.Principal{ID: front, State: "active", Areas: []string{"sales"}}
		}, StepDelegation, AgentsClosed},
		{"model", func(_ *world, _ *callctx.Call, question *Question) {
			question.Action, question.DataClass = "model.use", "internal"
			question.Resources[0] = Resource{Type: "Model", ID: "m-1", Attributes: map[string]any{
				"data_classes": []any{"internal"}, "location": "eu",
			}}
		}, StepAdmission, AdmissionClosed},
		{"another area", func(_ *world, _ *callctx.Call, question *Question) {
			question.Resources[0].Attributes["area"] = "finance"
		}, StepPolicies, RuleForbids},
		{"nobody permits", func(_ *world, _ *callctx.Call, question *Question) {
			question.Resources[0].Attributes["readers"] = []any{"g-board"}
		}, StepPolicies, NoPermit},
	} {
		t.Run(test.name, func(t *testing.T) {
			world := newWorld(t)
			call, question := callOf(anna), reading(document("doc-1"))
			test.change(world, &call, &question)
			decision := world.decide(call, question)
			finding := decision.Findings[0]
			if finding.Allowed || finding.Step != test.step || finding.Reason != test.reason {
				t.Errorf("finding %+v, expected step %d with %s", finding, test.step, test.reason)
			}
			if len(world.recorded) != 1 || decision.Evidence != proof {
				t.Errorf("the denial is not in the evidence: %+v", world.recorded)
			}
			if !decision.ReusableUntil.IsZero() {
				t.Error("a denial may be used again")
			}
			if asked := len(world.asked) > 0; asked != (test.step >= StepPrincipal) {
				t.Errorf("K02 was asked: %t, though step %d ended the decision", asked, test.step)
			}
		})
	}
}

func TestFailureIsNeverADenial(t *testing.T) {
	broken := errors.New("broken")
	for name, change := range map[string]func(world *world){
		"no current policies": func(world *world) { world.noRules = broken },
		"halt":                func(world *world) { world.halted = broken },
		"no facts":            func(world *world) { world.noFacts = broken },
		"no evidence":         func(world *world) { world.noEvidence = broken },
	} {
		t.Run(name, func(t *testing.T) {
			world := newWorld(t)
			change(world)
			decision, err := world.engine.Decide(t.Context(), callOf(anna), reading(document("doc-1")))
			if !errors.Is(err, broken) || decision.ID != "" {
				t.Errorf("decision %+v, error %v", decision, err)
			}
			if len(world.recorded) != 0 {
				t.Errorf("recorded %+v", world.recorded)
			}
		})
	}
}

func TestFirstFailingStepCounts(t *testing.T) {
	world := newWorld(t)
	world.people[anna].State = "suspended"
	call, question := callOf(anna), reading(document("doc-1"))
	call.Token.Actor = &callctx.Actor{Subject: agent}
	question.Resources[0].Attributes["area"] = "finance"
	if finding := world.decide(call, question).Findings[0]; finding.Reason != PrincipalInactive {
		t.Errorf("finding %+v", finding)
	}
	world.halted = errors.New("halted")
	if _, err := world.engine.Decide(t.Context(), call, question); !errors.Is(err, world.halted) {
		t.Errorf("the halt comes before the principal: %v", err)
	}
	call.Purpose = "curiosity"
	if finding := world.decide(call, question).Findings[0]; finding.Reason != PurposeUnknown {
		t.Errorf("the purpose comes before the halt: %+v", finding)
	}
}

func TestHaltCoversActionTypesButNotItsOwnEnd(t *testing.T) {
	world := newWorld(t)
	call := callOf(anna)
	call.Purpose, call.Caller = "act-on-behalf", "k11"
	target := Resource{Type: "Target", ID: "t-1", Attributes: map[string]any{
		"area": "sales", "data_class": "internal", "kind": "hr.leave", "owner": string(anna),
	}}
	world.decide(call, Question{Action: "package.write", ActionType: "hr.leave-request", Resources: []Resource{target}})
	if len(world.halts) != 1 || !slices.Equal(world.halts[0], []string{"package.write", "hr.leave-request"}) {
		t.Errorf("halts were checked for %v", world.halts)
	}
	world.halted = errors.New("halted")
	world.people[anna].Groups = []string{"halt-operators"}
	call.Purpose, call.Caller = "operations", "k14"
	scope := Resource{Type: "HaltScope", ID: "area/sales", Attributes: map[string]any{"scope": "area"}}
	for _, action := range []string{"halt.order", "halt.release"} {
		decision := world.decide(call, Question{Action: action, Resources: []Resource{scope}})
		if finding := decision.Findings[0]; !finding.Allowed {
			t.Errorf("%s during a halt: %+v", action, finding)
		}
	}
}

func TestAllowMayBeUsedAgainForAShortTimeOnly(t *testing.T) {
	world := newWorld(t)
	world.since = time.Now().Add(-4 * time.Second)
	call := callOf(anna)
	decision := world.decide(call, reading(document("doc-1")))
	if !decision.ReusableUntil.Equal(world.since.Add(facts.MaxAge)) {
		t.Errorf("reusable for %s after the facts were asked for", decision.ReusableUntil.Sub(world.since))
	}
	call.Token.Expires = time.Now().Add(2 * time.Second).Unix()
	if decision := world.decide(call, reading(document("doc-1"))); decision.ReusableUntil.Unix() != call.Token.Expires {
		t.Errorf("reusable until %s, longer than the token", decision.ReusableUntil)
	}
	own := Resource{Type: "Target", ID: "t-1", Attributes: map[string]any{
		"area": "sales", "data_class": "internal", "kind": "calendar", "owner": string(anna),
	}}
	call.Purpose, call.Caller = "act-on-behalf", "k11"
	written := world.decide(call, Question{Action: "calendar.write", Resources: []Resource{own}})
	if !written.Findings[0].Allowed || !written.ReusableUntil.IsZero() {
		t.Errorf("an action may be used again: %+v", written)
	}
}
