// Tests of the questions that only the shipped rules decide, also in an area whose rules nobody knows.

package decision

import (
	"errors"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

// administering asks as K01 whether somebody may do something with a policy set of the area sales.
func administering(person wire.Pseudonym, action string) (callctx.Call, Question) {
	call := callOf(person)
	call.Purpose, call.Caller = "operations", "k01"
	return call, Question{Action: action, Resources: []Resource{{
		Type: "PolicySet", ID: "sales-rules", Attributes: map[string]any{"area": "sales"},
	}}}
}

// halting asks as K14 about halts of some scopes in one question.
func halting(person wire.Pseudonym, action string, scopes ...string) (callctx.Call, Question) {
	call, question := administering(person, action)
	call.Caller, question.Resources, question.Batch = "k14", nil, len(scopes) > 1
	for _, scope := range scopes {
		kind, _, _ := strings.Cut(scope, "/")
		question.Resources = append(question.Resources, Resource{
			Type: "HaltScope", ID: scope, Attributes: map[string]any{"scope": kind},
		})
	}
	return call, question
}

// The same people administer and stop in every area. It makes no difference what the rules of the area say,
// nor whether anybody knows them, and no version in shadow mode is compared.
func TestOnlyTheShippedRulesDecideAboutFixedActions(t *testing.T) {
	for name, test := range map[string]struct {
		area    []*policy.Set
		failure error
	}{
		"no rules of its own":          {nil, nil},
		"rules that permit everything": {[]*policy.Set{oneRule(t, `permit (principal, action, resource);`)}, nil},
		"unknown rules":                {nil, ErrOutdated},
	} {
		t.Run(name, func(t *testing.T) {
			world := newWorld(t, test.area...)
			world.noRules = test.failure
			world.people[clara].Groups = []string{"policy-admins", "halt-installation"}
			world.observe(oneRule(t, `forbid (principal, action, resource);`))
			shipped, err := world.engine.Rules.Shipped()
			if err != nil {
				t.Fatal(err)
			}
			for _, person := range []wire.Pseudonym{clara, anna} {
				for _, action := range []string{"policy.read", "policy.manage"} {
					made := world.decide(administering(person, action))
					if made.Findings[0].Allowed != (person == clara) || made.PolicyVersion != shipped.Version {
						t.Errorf("%s by %s: %+v", action, person, made)
					}
				}
			}
			if made := world.decide(administering(clara, "policy.approve")); made.Findings[0].Reason != RuleForbids {
				t.Errorf("nobody approves alone: %+v", made.Findings)
			}
			made := world.decide(halting(clara, "halt.release", "installation", "agent/a-1", "tool/t-1"))
			if !made.Findings[0].Allowed || made.Findings[1].Reason != NoPermit || made.Findings[2].Reason != NoPermit {
				t.Errorf("somebody who may release only the installation: %+v", made.Findings)
			}
			if len(world.recorded) != 6 {
				t.Errorf("%d decisions are in the evidence", len(world.recorded))
			}
			if waiting := world.engine.Comparer.waiting.Load(); waiting != 0 {
				t.Errorf("%d resources wait for the version in shadow mode", waiting)
			}
		})
	}
}

// About everything else the rules of the area decide, so nobody gets an answer while they are not known.
func TestWithoutTheRulesOfTheAreaEverythingElseHalts(t *testing.T) {
	world := newWorld(t)
	world.noRules = ErrOutdated
	made, err := world.engine.Decide(t.Context(), callOf(anna), reading(document("doc-1")))
	if !errors.Is(err, ErrOutdated) || len(world.recorded) != 0 {
		t.Errorf("%+v, %v", made, err)
	}
}
