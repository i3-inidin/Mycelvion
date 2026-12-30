// Tests of what a policy set may contain.

package policy

import (
	"strings"
	"testing"
)

func TestReadRulesFindsWhatIsWrong(t *testing.T) {
	const (
		scope  = `(principal, action == Mycelvion::Action::"read", resource is Mycelvion::Target)`
		permit = "permit " + scope + ";"
		forbid = "forbid " + scope + ";"
		head   = `@id("sales.one") @reason("test") `
	)
	for _, test := range []struct {
		name  string
		tier  Tier
		text  string
		fault string
	}{
		{"a rule that permits", Area, head + permit, ""},
		{"a rule that forbids", Area, head + forbid, ""},
		{"no rules", Area, "// nothing", ""},
		{"a rule with a feature", Area, `@feature("people.manager-absence-read") ` + head + permit, ""},
		{"no Cedar", Area, "allow everything", "parser error"},
		{"no ID", Area, `@reason("test") ` + permit, "rule in line 1 needs an @id"},
		{"ID of another set", Area, `@id("finance.one") @reason("test") ` + permit, `begins with "sales."`},
		{"ID with capitals", Area, `@id("sales.One") @reason("test") ` + permit, "needs an @id"},
		{"no reason", Area, `@id("sales.one") ` + permit, "needs a @reason"},
		{"same ID twice", Area, head + permit + head + forbid, "has the ID of another rule"},
		{"misspelt feature", Area, `@featur("people.x") ` + head + permit, "unknown annotation @featur"},
		{"feature that forbids", Area, `@feature("people.x") ` + head + forbid, "names a feature"},
		{"feature without a name", Area, `@feature("") ` + head + permit, "names a feature"},
		{"baseline that permits", Baseline, head + permit, "permits, but the baseline only forbids"},
		{"default that forbids", Default, head + forbid, "forbids, but an area could leave it out"},
		{
			"unknown attribute", Area,
			head + strings.TrimSuffix(permit, ";") + ` when { resource.colour == "red" };`,
			"does not fit the entity model",
		},
		{
			"optional attribute without a look whether it is there", Area,
			head + strings.TrimSuffix(permit, ";") + ` when { resource.owner == principal };`,
			"does not fit the entity model",
		},
		{
			"unknown action", Area,
			head + `permit (principal, action == Mycelvion::Action::"reed", resource);`,
			"does not fit the entity model",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := shipped(t).Schema.ReadRules("sales", test.tier, []byte(test.text))
			if test.fault == "" && err != nil {
				t.Errorf("refused: %v", err)
			}
			if test.fault != "" && (err == nil || !strings.Contains(err.Error(), test.fault)) {
				t.Errorf("error %v, expected one with %q", err, test.fault)
			}
		})
	}
}
