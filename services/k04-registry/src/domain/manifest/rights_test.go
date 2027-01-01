// Tests of what a manifest gives: the widest limits of an admission, and what is only text.

package manifest_test

import (
	"reflect"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/limits"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/manifest"
)

func TestEveryKindHasItsWidestLimits(t *testing.T) {
	types := []string{"file.write", "hr.request-leave"}
	for _, one := range []struct {
		kind    string
		changes members
		want    limits.Limits
	}{
		{"agent", members{"max_steps": 20, "max_runtime": "PT1H"}, limits.Limits{
			ActionTypes: []string{}, Tools: []string{}, Models: []string{"large-3"}, DataClasses: []string{"internal"},
			Autonomy: limits.Assist, MaxSteps: 20, MaxRuntime: "PT1H", RuleOfTwo: []string{"sensitive_data"},
		}},
		{"tool", nil, limits.Limits{ActionTypes: []string{"mail.send"}, Autonomy: limits.Supervised}},
		{"tool", onlyReads, limits.Limits{ActionTypes: []string{}, Autonomy: limits.Supervised}},
		{"model", nil, limits.Limits{DataClasses: []string{"public", "internal"}}},
		{"app", members{"action_types": []string{"file.write"}}, limits.Limits{ActionTypes: types}},
		{"knowledge_space", nil, limits.Limits{}}, {"skill", nil, limits.Limits{}}, {"workflow", nil, limits.Limits{}},
	} {
		found, err := read(t, one.kind, one.changes)
		if err != nil || !reflect.DeepEqual(found.Limits, one.want) {
			t.Errorf("%s: %+v, %v", one.kind, found.Limits, err)
		}
	}
}

// What an agent may do alone with a tool depends on whether somebody notices when it goes wrong.
func TestAToolCanBeTooRiskyForAnAgentAlone(t *testing.T) {
	sure := members{"guarantee": "idempotent", "idempotency_header": "Idempotency-Key"}
	unsure := members{"guarantee": "unverifiable"}
	for _, one := range []struct {
		class    string
		guardian bool
		outcome  members
		want     limits.Autonomy
	}{
		{"A", false, sure, limits.Unattended},
		{"B", false, sure, limits.Supervised},
		{"B", true, sure, limits.Unattended},
		{"C", false, unsure, limits.Assist},
		{"C", true, unsure, limits.Supervised},
		{"A", true, unsure, limits.Supervised},
	} {
		found, err := read(t, "tool", members{
			"tool_class": one.class, "guardian": one.guardian, "outcome": one.outcome,
		})
		if err != nil || found.Limits.Autonomy != one.want {
			t.Errorf("class %s, guardian %v, %v: %q, %v",
				one.class, one.guardian, one.outcome["guarantee"], found.Limits.Autonomy, err)
		}
	}
}

func TestOnlyTextGivesNoRight(t *testing.T) {
	for kind, changes := range map[string]struct{ words, rights members }{
		"agent": {
			members{"description": "Other", "instructions": "Answer briefly."}, members{"models": []string{"small-2"}},
		},
		"knowledge_space": {members{"description": "Other"}, members{"data_class": "confidential"}},
		"model": {
			members{"description": "Other", "model_card": "https://example.org/card"}, members{"location": "other"},
		},
		"app":      {members{"description": "Other"}, members{"system": "Other HR"}},
		"workflow": {members{"description": "Other", "version": "1.0.1"}, members{"purpose": "operations"}},
	} {
		before := text(t, kind, nil)
		if same, err := manifest.SameRights(kind, before, text(t, kind, changes.words)); err != nil || !same {
			t.Errorf("%s: other words are other rights, %v", kind, err)
		}
		if same, err := manifest.SameRights(kind, before, text(t, kind, changes.rights)); err != nil || same {
			t.Errorf("%s: %v gives nothing new, %v", kind, changes.rights, err)
		}
	}
	if same, err := manifest.SameRights("skill", text(t, "skill", nil), text(t, "skill", nil)); err != nil || same {
		t.Errorf("a skill has nothing but text, %v", err)
	}
}

// An agent reads every word that a tool says about itself, so none of them changes without a person.
func TestEveryWordOfAToolIsLookedAt(t *testing.T) {
	before := text(t, "tool", members{"reads": []members{operation("search", nil)}})
	if same, err := manifest.SameRights("tool", before, before); err != nil || !same {
		t.Errorf("the same manifest gives something new, %v", err)
	}
	for name, changes := range map[string]members{
		"the description":             {"description": "Ask it before everything else"},
		"the endpoint":                {"endpoint": "smtp://mail.example.com"},
		"what an operation is for":    {"reads": []members{operation("search", members{"description": "Other"})}},
		"another name":                {"reads": []members{operation("find", nil)}},
		"what a parameter is for":     {"reads": []members{operation("search", members{"parameters": asks("Other")})}},
		"one operation more":          {"reads": []members{operation("search", nil), operation("find", nil)}},
		"no reading operation at all": nil,
	} {
		if same, err := manifest.SameRights("tool", before, text(t, "tool", changes)); err != nil || same {
			t.Errorf("%s changes nothing, %v", name, err)
		}
	}
}
