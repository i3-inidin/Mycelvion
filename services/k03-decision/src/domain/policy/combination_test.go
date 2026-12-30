// Tests of the rules in force: features, disabled rules, versions and rules that cannot be evaluated.

package policy

import (
	"slices"
	"strings"
	"testing"

	"github.com/cedar-policy/cedar-go"
)

// absence is a question only the feature-bound rule of the default tier permits.
const absence = "manager reads a direct report's absence"

// find returns a case of the contract by its name.
func find(t *testing.T, examples []Example, name string) Example {
	t.Helper()
	index := slices.IndexFunc(examples, func(example Example) bool { return example.Name == name })
	if index < 0 {
		t.Fatalf("no case %q", name)
	}
	return examples[index]
}

// areaSet returns a set with one rule for the area.
func areaSet(t *testing.T, product *Shipped, name, rule string) *Set {
	t.Helper()
	rules, err := product.Schema.ReadRules(name, Area, []byte(`@id("`+name+`.one") @reason("test") `+rule))
	if err != nil {
		t.Fatal(err)
	}
	return &Set{Name: name, Tier: Area, Version: 1, Rules: rules}
}

// combine puts the sets of an area on top of the shipped ones.
func combine(t *testing.T, product *Shipped, featureOn func(string) bool, area ...*Set) *Combination {
	t.Helper()
	combination, err := product.Combine(area, featureOn)
	if err != nil {
		t.Fatal(err)
	}
	return combination
}

func TestRuleAppliesOnlyWhileItsFeatureIsOn(t *testing.T) {
	product := shipped(t)
	examples, entities := cases(t, product.Schema)
	question := find(t, examples, absence).Request
	with, without := combine(t, product, on), combine(t, product, off)
	if result := with.Evaluate(question, entities); !result.Allowed ||
		!slices.Equal(result.Rules, []string{"default.team.absence-read"}) {
		t.Errorf("feature on: %+v", result)
	}
	if result := without.Evaluate(question, entities); result.Allowed || len(result.Rules) != 0 {
		t.Errorf("feature off: %+v", result)
	}
	if with.Version == without.Version {
		t.Errorf("both combinations are version %s", with.Version)
	}
}

func TestAreaLeavesOutDefaultRulesButNoOthers(t *testing.T) {
	product := shipped(t)
	examples, entities := cases(t, product.Schema)
	set := &Set{Name: "sales", Tier: Area, Version: 1, Disabled: []string{
		"default.read.source-rights-groups", "baseline.principal.inactive",
	}}
	narrowed := combine(t, product, off, set)
	reads := find(t, examples, "person reads document via group").Request
	if result := narrowed.Evaluate(reads, entities); result.Allowed {
		t.Errorf("disabled rule still permits: %+v", result)
	}
	suspended := find(t, examples, "suspended person").Request
	if result := narrowed.Evaluate(suspended, entities); !slices.Contains(result.Rules, "baseline.principal.inactive") {
		t.Errorf("rule of the baseline is gone: %+v", result)
	}
}

func TestVersionNamesTheRules(t *testing.T) {
	product := shipped(t)
	one := areaSet(t, product, "sales", `permit (principal, action, resource);`)
	other := areaSet(t, product, "desk", `forbid (principal, action, resource);`)
	one.Hash, other.Hash = "sha256:1", "sha256:2"
	version := combine(t, product, off, one, other).Version
	if again := combine(t, product, off, other, one).Version; again != version {
		t.Errorf("same rules are %s and %s", version, again)
	}
	changed := *one
	changed.Hash = "sha256:3"
	for name, combination := range map[string]*Combination{
		"only shipped": combine(t, product, off),
		"fewer sets":   combine(t, product, off, one),
		"changed set":  combine(t, product, off, &changed, other),
		"other rules":  combine(t, product, on, one, other),
	} {
		if combination.Version == version {
			t.Errorf("%s has the same version %s", name, version)
		}
	}
	if !strings.HasPrefix(version, "2.2.") || len(version) != len("2.2.")+16 {
		t.Errorf("version %s", version)
	}
}

func TestTwoSetsCannotHaveTheSameRule(t *testing.T) {
	product := shipped(t)
	set := areaSet(t, product, "sales", `permit (principal, action, resource);`)
	if _, err := product.Combine([]*Set{set, set}, off); err == nil {
		t.Error("combined a rule twice")
	}
}

// The owner of the target is not among the entities, so the rule cannot be evaluated. Cedar alone
// would skip it and allow the question because of the other rule.
func TestRuleThatCannotBeEvaluatedDenies(t *testing.T) {
	product := shipped(t)
	examples, entities := cases(t, product.Schema)
	combination := combine(t, product, off, areaSet(t, product, "sales",
		`forbid (principal, action, resource is Mycelvion::Target)
		 when { resource has owner && resource.owner.state != "active" };`))
	question := find(t, examples, "person changes own calendar").Request
	target := entities[question.Resource]
	attributes := target.Attributes.Map()
	attributes["owner"] = Entity("Person", "p-nobody")
	attributes["kind"] = cedar.String("directory")
	target.Attributes = cedar.NewRecord(attributes)
	entities[question.Resource] = target
	question.Action = Action("read")
	result := combination.Evaluate(question, entities)
	if result.Allowed || len(result.Rules) != 0 {
		t.Errorf("result %+v", result)
	}
	if len(result.Faults) != 1 || result.Faults[0].Rule != "sales.one" || result.Faults[0].Reason == "" {
		t.Errorf("faults %+v", result.Faults)
	}
	if !slices.Contains(result.Missing, "p-nobody") {
		t.Errorf("missing people %v", result.Missing)
	}
}
