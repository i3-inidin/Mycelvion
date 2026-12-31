// Tests of the actions about which only the shipped rules decide.

package policy

import (
	"slices"
	"testing"
)

// K03 has to know the rules about these actions always, so none of them can depend on an operator feature.
func TestTheFixedActionsNeedNoFeature(t *testing.T) {
	product := shipped(t)
	var about []string
	for _, rule := range product.Default.Rules {
		actions, _ := rule.Fixed()
		if len(actions) > 0 && rule.Feature != "" {
			t.Errorf("%s depends on %s", rule.ID, rule.Feature)
		}
		about = append(about, actions...)
	}
	for _, action := range fixed {
		if !product.Schema.HasAction(action) || !slices.Contains(about, action) {
			t.Errorf("no shipped rule permits %s to anybody", action)
		}
	}
}

// Whoever puts sets like these into force could not correct them otherwise.
func TestNoAreaChangesWhoAdministersAndWhoStops(t *testing.T) {
	product := shipped(t)
	locked := areaSet(t, product, "sales", `forbid (principal, action, resource);`)
	locked.Disabled = []string{
		"default.policy.admins-manage", "default.halt.operators", "default.halt.installation",
		"default.review.reviewers-read",
	}
	open := areaSet(t, product, "desk", `permit (principal, action, resource);`)
	broken := areaSet(t, product, "works",
		`forbid (principal, action, resource) when { 9223372036854775807 + 1 == 0 };`)
	alone, together := combine(t, product), combine(t, product, locked, open, broken)
	asked := 0
	for _, example := range product.Examples {
		if !IsFixed(example.Action) {
			continue
		}
		asked++
		for name, rules := range map[string]*Combination{"without sets": alone, "with sets": together} {
			if err := rules.Check(example, product.Entities); err != nil {
				t.Errorf("%s of the area: %v", name, err)
			}
		}
	}
	if asked < 10 {
		t.Errorf("the contract has only %d examples", asked)
	}
	others := question(t, product, "reviewer reads the rules")
	if !alone.Evaluate(others, product.Entities).Allowed || together.Evaluate(others, product.Entities).Allowed {
		t.Error("the area does not decide about anything else either")
	}
}

func TestARuleNamesActionsInItsScope(t *testing.T) {
	product := shipped(t)
	for scope, expected := range map[string]struct {
		actions []string
		isAll   bool
	}{
		`action == Mycelvion::Action::"halt.order", resource)`: {[]string{"halt.order"}, true},
		`action in Mycelvion::Action::"halt.order", resource)`: {[]string{"halt.order"}, true},
		`action in [Mycelvion::Action::"read", Mycelvion::Action::"policy.read"], resource)`: {
			[]string{"policy.read"}, false,
		},
		`action == Mycelvion::Action::"read", resource)`:                       {nil, false},
		`action, resource)`:                                                    {nil, false},
		`action, resource) when { action == Mycelvion::Action::"halt.order" }`: {nil, false},
	} {
		rule := areaSet(t, product, "sales", `permit (principal, `+scope+`;`).Rules[0]
		if actions, isAll := rule.Fixed(); !slices.Equal(actions, expected.actions) || isAll != expected.isAll {
			t.Errorf("%s: %q, %t", scope, actions, isAll)
		}
	}
}
