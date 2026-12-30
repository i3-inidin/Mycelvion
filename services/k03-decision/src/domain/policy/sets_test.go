// Tests of rules that belong to an operator feature (ADR-0028).

package policy

import (
	"slices"
	"testing"
)

const (
	// absence is a question only the feature-bound rule of the default tier permits.
	absence = "manager reads a direct report's absence"
	// absences is the feature of that rule.
	absences = "people.manager-absence-read"
)

// with puts sets of an area on top of the shipped ones.
func with(t *testing.T, product *Shipped, own ...*Set) *Sets {
	t.Helper()
	sets, err := product.With(own...)
	if err != nil {
		t.Fatal(err)
	}
	return sets
}

// apply returns the rules that apply while these features are on.
func apply(t *testing.T, sets *Sets, on ...string) *Combination {
	t.Helper()
	combination, err := sets.Apply(on)
	if err != nil {
		t.Fatal(err)
	}
	return combination
}

func TestRuleAppliesOnlyWhileItsFeatureIsOn(t *testing.T) {
	product := shipped(t)
	sets, asked := with(t, product), question(t, product, absence)
	on, off := apply(t, sets, absences), apply(t, sets)
	if result := on.Evaluate(asked, product.Entities); !result.Allowed ||
		!slices.Equal(result.Rules, []string{"default.team.absence-read"}) {
		t.Errorf("feature on: %+v", result)
	}
	if result := off.Evaluate(asked, product.Entities); result.Allowed || len(result.Rules) != 0 {
		t.Errorf("feature off: %+v", result)
	}
	if on.Version == off.Version {
		t.Errorf("both combinations are version %s", on.Version)
	}
	if again := with(t, product); again.Name != sets.Name || !slices.Equal(again.Features, []string{absences}) {
		t.Errorf("the same sets are %s and %s, with rules for %v", again.Name, sets.Name, again.Features)
	}
}

// Every question asks for the rules, so they are not put together again.
func TestOnlyTheFeaturesOfTheRulesMatter(t *testing.T) {
	sets := with(t, shipped(t))
	if apply(t, sets, "front.agents", absences) != apply(t, sets, absences) {
		t.Error("a feature that no rule belongs to makes other rules")
	}
	if apply(t, sets, "front.agents") != apply(t, sets) {
		t.Error("the rules without a feature are not kept")
	}
}

func TestAnAreaHasItsOwnFeatureBoundRules(t *testing.T) {
	product := shipped(t)
	own := areaSet(t, product, "sales", `@feature("people.x") permit (principal, action, resource);`)
	sets, asked := with(t, product, own), question(t, product, absence)
	for name, test := range map[string]struct {
		on    []string
		rules []string
	}{
		"none":      {nil, []string{}},
		"its own":   {[]string{"people.x"}, []string{"sales.one"}},
		"all":       {sets.Features, []string{"default.team.absence-read", "sales.one"}},
		"the other": {[]string{absences}, []string{"default.team.absence-read"}},
	} {
		result := apply(t, sets, test.on...).Evaluate(asked, product.Entities)
		if !slices.Equal(result.Rules, test.rules) {
			t.Errorf("%s: %+v", name, result)
		}
	}
}
