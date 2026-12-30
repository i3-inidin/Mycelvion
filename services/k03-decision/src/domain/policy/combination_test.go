// Tests of the rules in force: features, disabled rules, versions and rules that cannot be evaluated.

package policy

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/cedar-policy/cedar-go"
)

// absence is a question only the feature-bound rule of the default tier permits.
const absence = "manager reads a direct report's absence"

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
	asked := question(t, product, absence)
	with, without := combine(t, product, on), combine(t, product, off)
	if result := with.Evaluate(asked, product.Entities); !result.Allowed ||
		!slices.Equal(result.Rules, []string{"default.team.absence-read"}) {
		t.Errorf("feature on: %+v", result)
	}
	if result := without.Evaluate(asked, product.Entities); result.Allowed || len(result.Rules) != 0 {
		t.Errorf("feature off: %+v", result)
	}
	if with.Version == without.Version {
		t.Errorf("both combinations are version %s", with.Version)
	}
}

func TestAreaLeavesOutDefaultRulesButNoOthers(t *testing.T) {
	product := shipped(t)
	set := &Set{Name: "sales", Tier: Area, Version: 1, Disabled: []string{
		"default.read.source-rights-groups", "baseline.principal.inactive",
	}}
	narrowed := combine(t, product, off, set)
	reads := question(t, product, "person reads document via group")
	if result := narrowed.Evaluate(reads, product.Entities); result.Allowed {
		t.Errorf("disabled rule still permits: %+v", result)
	}
	suspended := question(t, product, "suspended person")
	if result := narrowed.Evaluate(suspended, product.Entities); !slices.Contains(result.Rules,
		"baseline.principal.inactive") {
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
	shippedVersions := fmt.Sprintf("%d.%d.", product.Baseline.Version, product.Default.Version)
	if !strings.HasPrefix(version, shippedVersions) || len(version) != len(shippedVersions)+16 {
		t.Errorf("version %s", version)
	}
}

func TestTooManyRulesHaveNoRoomInTheEvidence(t *testing.T) {
	product := shipped(t)
	var text strings.Builder
	for number := range maxRules {
		text.WriteString(`@id("sales.` + strconv.Itoa(number) + `") @reason("test")
			permit (principal, action, resource);`)
	}
	rules, err := product.Schema.ReadRules("sales", Area, []byte(text.String()))
	if err != nil {
		t.Fatal(err)
	}
	set := &Set{Name: "sales", Tier: Area, Version: 1, Rules: rules}
	if _, err := product.Combine([]*Set{set}, off); err == nil {
		t.Error("combined more rules than an entry can name")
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
	entities := product.Entities
	combination := combine(t, product, off, areaSet(t, product, "sales",
		`forbid (principal, action, resource is Mycelvion::Target)
		 when { resource has owner && resource.owner.state != "active" };`))
	asked := question(t, product, "person changes own calendar")
	target := entities[asked.Resource]
	attributes := target.Attributes.Map()
	attributes["owner"] = Entity("Person", "p-nobody")
	attributes["kind"] = cedar.String("directory")
	target.Attributes = cedar.NewRecord(attributes)
	entities[asked.Resource] = target
	asked.Action = Action("read")
	result := combination.Evaluate(asked, entities)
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
