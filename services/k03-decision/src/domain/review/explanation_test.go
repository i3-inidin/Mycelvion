// Tests of what an explanation derives from an entry.

package review

import (
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
)

const (
	person  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	agent   wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp44"
	account wire.Pseudonym = "sa-01h2xcejqtf2nbrexx3vqjhp45"
)

// denied returns a denial of a step.
func denied(step decision.Step, reason decision.Reason, rules ...string) decision.Finding {
	return decision.Finding{Step: step, Reason: reason, Rules: rules}
}

// The outcomes are written with their first letters: passed, failed, skipped.
func TestEveryStepHasAnOutcome(t *testing.T) {
	allow := decision.Finding{Allowed: true, Rules: []string{"default.one"}}
	for name, test := range map[string]struct {
		past     Past
		outcomes string
	}{
		"allowed":       {Past{Finding: allow, Principal: person, Action: "read"}, "pppsspp"},
		"allowed model": {Past{Finding: allow, Principal: person, Action: "model.use"}, "pppsppp"},
		"end of a halt": {Past{Finding: allow, Principal: person, Action: "halt.release"}, "pspsspp"},
		"unknown purpose": {
			Past{Finding: denied(1, decision.PurposeUnknown), Principal: person, Action: "read"}, "fsssssp",
		},
		"inactive person": {
			Past{Finding: denied(3, decision.PrincipalInactive), Principal: person, Action: "read"}, "ppfsssp",
		},
		"allowed agent": {Past{Finding: allow, Principal: person, Actor: agent, Action: "read"}, "ppppppp"},
		"component between": {
			Past{Finding: allow, Principal: person, Actor: "s-k01-mcp", Action: "read"}, "pppsspp",
		},
		"agent without the scope": {
			Past{Finding: denied(4, decision.ScopeNotCovered), Principal: person, Actor: agent, Action: "read"},
			"pppfssp",
		},
		"agent of an account": {
			Past{Finding: denied(5, decision.AgentNotAdmitted), Principal: account, Actor: agent, Action: "read"},
			"ppppfsp",
		},
		"unknown model": {
			Past{Finding: denied(5, decision.ModelNotAdmitted), Principal: person, Action: "model.use"}, "pppsfsp",
		},
		"forbidden": {
			Past{Finding: denied(6, decision.RuleForbids, "baseline.one"), Principal: person, Action: "read"},
			"pppssfp",
		},
	} {
		explained := explain(test.past)
		var outcomes strings.Builder
		for _, outcome := range explained.Outcomes {
			outcomes.WriteByte(outcome[0])
		}
		if outcomes.String() != test.outcomes {
			t.Errorf("%s: %s", name, outcomes.String())
		}
	}
}

func TestRulesAreNamedByWhatTheyDid(t *testing.T) {
	rules := []string{"one", "two"}
	for name, test := range map[string]struct {
		finding          decision.Finding
		permits, forbids []string
	}{
		"allowed":   {decision.Finding{Allowed: true, Rules: rules}, rules, nil},
		"forbidden": {denied(6, decision.RuleForbids, rules...), nil, rules},
		// A rule that could not be evaluated has done neither. It is among the rules of the decision.
		"broken rule": {denied(6, decision.RuleError, rules...), nil, nil},
	} {
		explained := explain(Past{Finding: test.finding, Principal: person, Action: "read"})
		if !slices.Equal(explained.Permits, test.permits) || !slices.Equal(explained.Forbids, test.forbids) {
			t.Errorf("%s: permits %v, forbids %v", name, explained.Permits, explained.Forbids)
		}
	}
}
