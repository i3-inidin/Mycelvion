// Tests of the checks: what a policy set must not do, and how the proposer learns it.

package lifecycle

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

func TestSetThatFailsItsChecksIsNotStored(t *testing.T) {
	for name, test := range map[string]struct {
		change func(content *Content)
		// flaws are parts of the findings, in their order.
		flaws []string
	}{
		"name of a shipped set": {func(content *Content) {
			content.Set, content.Policies = "baseline.sales", ""
		}, []string{"the name baseline belongs"}},
		"no Cedar": {func(content *Content) {
			content.Policies = "allow everything"
		}, []string{""}},
		"two mistakes at once": {func(content *Content) {
			content.Policies += "\n" + `@id("other.read") permit (principal, action, resource);`
		}, []string{`other.read needs an @id`, `other.read needs a @reason`}},
		"unknown attribute": {func(content *Content) {
			content.Policies = strings.Replace(readers, "principal in", "resource.colour == 3 && principal in", 1)
		}, []string{"sales.read does not fit the entity model"}},
		"disables what is not of the default tier": {func(content *Content) {
			content.Disabled = []string{"default.read.everything"}
		}, []string{"default.read.everything is no rule"}},
		"disables who administers": {func(content *Content) {
			content.Disabled = []string{"default.review.reviewers-read", "default.halt.operators"}
		}, []string{
			"default.review.reviewers-read cannot be disabled, because it is about policy.read",
			"default.halt.operators cannot be disabled, because it is about halt.order, halt.release",
		}},
		"rule that never counts": {func(content *Content) {
			content.Policies += "\n" + `@id("sales.stop") @reason("test")
permit (principal, action in [Mycelvion::Action::"read", Mycelvion::Action::"halt.order"], resource);`
		}, []string{"sales.stop is about halt.order, which only the shipped rules decide"}},
		"does not do what its test says": {func(content *Content) {
			content.Tests[0].Expected = policy.Deny
		}, []string{`example "a member of the team reads": allowed by sales.read`}},
		"permits less than its test says": {func(content *Content) {
			content.Policies = ""
		}, []string{`example "a member of the team reads": denied, because no rule permits it`}},
		"test outside the entity model": {func(content *Content) {
			content.Tests[0].Resource = `Robot::"r2"`
		}, []string{`example "a member of the team reads"`}},
		"rule of a feature that is off in the test": {func(content *Content) {
			content.Policies = bound(absences)
		}, []string{"denied, because no rule permits it"}},
		"rule of a feature that others enforce": {func(content *Content) {
			content.Policies = bound("front.agents")
		}, []string{"sales.read belongs to front.agents"}},
		"test with a feature that others enforce": {func(content *Content) {
			content.Tests[0].Features = []string{absences, "front.agents"}
		}, []string{`example "a member of the team reads" needs front.agents`}},
		"changes a shipped entity": {func(content *Content) {
			content.Entities = []jsontext.Value{jsontext.Value(
				`{"uid": {"type": "Mycelvion::Area", "id": "sales"}, "attrs": {}, "parents": []}`)}
		}, []string{"is one of the shipped examples"}},
	} {
		t.Run(name, func(t *testing.T) {
			world, content := newWorld(t), proposal()
			test.change(&content)
			_, err := world.admin.Propose(t.Context(), by(dora), content)
			var flaws Flaws
			if !errors.As(err, &flaws) || len(flaws) < len(test.flaws) {
				t.Fatalf("findings %q", err)
			}
			for index, part := range test.flaws {
				if !strings.Contains(flaws[index], part) {
					t.Errorf("finding %q, expected %q", flaws[index], part)
				}
			}
			if len(world.steps) != 0 {
				t.Error("the set was stored")
			}
		})
	}
}

// bound returns the rule for the readers so that it belongs to a feature.
func bound(feature string) string {
	return strings.Replace(readers, "@reason", `@feature("`+feature+`") @reason`, 1)
}

// A test names the features that are on, so a set can show what its rules do with and without them.
func TestSetShowsWhatAFeatureOpens(t *testing.T) {
	world, content := newWorld(t), proposal()
	content.Policies = bound(absences)
	with, without := content.Tests[0], content.Tests[0]
	with.Features = []string{absences}
	without.Name, without.Expected = "nobody reads without the feature", policy.Deny
	content.Tests = []policy.Example{with, without}
	world.propose(content)
}

func TestSetCanBringItsOwnEntities(t *testing.T) {
	world, content := newWorld(t), proposal()
	content.Entities = []jsontext.Value{jsontext.Value(`{"uid": {"type": "Mycelvion::Person", "id": "p-zoe"},
	  "attrs": {"areas": [{"__entity": {"type": "Mycelvion::Area", "id": "sales"}}], "state": "active"},
	  "parents": [{"type": "Mycelvion::Group", "id": "sales-team"}]}`)}
	content.Tests[0].Principal = `Person::"p-zoe"`
	world.propose(content)
}

// The rules of an area come together: what one set permits, another one of the area can forbid.
func TestSetIsCheckedTogetherWithTheOthersOfItsArea(t *testing.T) {
	world, other := newWorld(t), proposal()
	other.Set, other.Disabled = "strict", nil
	other.Policies = `@id("strict.none") @reason("test") forbid (principal, action, resource);`
	world.versions = []Version{world.stored(other, 1, Active)}
	_, err := world.admin.Propose(t.Context(), by(dora), proposal())
	var flaws Flaws
	if !errors.As(err, &flaws) || !strings.Contains(flaws[0], "denied by strict.none") {
		t.Errorf("findings %q", err)
	}
}

func TestFindingsHaveALimit(t *testing.T) {
	world, content := newWorld(t), proposal()
	content.Policies, content.Tests[0].Name = "", strings.Repeat("ä", maxFlaw)
	for range 3 * maxFlaws {
		content.Tests = append(content.Tests, content.Tests[0])
	}
	_, err := world.admin.Propose(t.Context(), by(dora), content)
	var flaws Flaws
	if !errors.As(err, &flaws) || len(flaws) != maxFlaws {
		t.Fatalf("%d findings", len(flaws))
	}
	if len(flaws[0]) > maxFlaw || !utf8.ValidString(flaws[0]) {
		t.Errorf("finding of %d bytes: %q", len(flaws[0]), flaws[0])
	}
}
