// Tests of questions about many resources, of what callers say about them, and of rules that look at
// other people.

package decision

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestEveryResourceGetsItsOwnResult(t *testing.T) {
	world := newWorld(t)
	restricted, elsewhere := document("doc-2"), document("doc-3")
	restricted.Attributes["readers"] = []any{"g-board"}
	elsewhere.Attributes["area"] = "finance"
	target := Resource{Type: "Target", ID: "t-1", Attributes: map[string]any{
		"area": "sales", "data_class": "internal", "kind": "directory",
	}}
	agentEntry := Resource{Type: "Agent", ID: string(agent)}
	decision := world.decide(callOf(anna), reading(document("doc-1"), restricted, elsewhere, target, agentEntry))
	var results []string
	for _, finding := range decision.Findings {
		results = append(results, fmt.Sprintf("%t %s %v", finding.Allowed, finding.Reason, finding.Rules))
	}
	expected := []string{
		"true  [default.read.source-rights-groups]",
		"false no_permit []",
		"false rule_forbids [baseline.area.resource]",
		"true  [default.org.directory-read]",
		"false action_not_applicable []",
	}
	if !slices.Equal(results, expected) {
		t.Errorf("results %q", results)
	}
	if len(world.asked) != 1 || len(world.recorded) != 1 || len(world.halts) != 1 {
		t.Errorf("facts %d, evidence %d, halts %d times", len(world.asked), len(world.recorded), len(world.halts))
	}
	if !decision.ReusableUntil.IsZero() {
		t.Error("a batch has no time of its own")
	}
	if _, common := decision.Common(); common {
		t.Error("the results have nothing in common")
	}
	world.people[anna].State = "suspended"
	decision = world.decide(callOf(anna), reading(document("doc-1"), restricted))
	if finding, common := decision.Common(); !common || finding.Reason != PrincipalInactive {
		t.Errorf("common finding %+v, %t", finding, common)
	}
}

func TestQuestionMustBeUnderstood(t *testing.T) {
	entry := func(kind, id string, attributes ...string) Resource {
		made := Resource{Type: kind, ID: id, Attributes: map[string]any{}}
		for pair := range slices.Chunk(attributes, 2) {
			made.Attributes[pair[0]] = pair[1]
		}
		return made
	}
	incomplete, unknown := document("doc-2"), document("doc-2")
	delete(incomplete.Attributes, "area")
	unknown.Attributes["embargo"] = "2027"
	for _, test := range []struct {
		name, action string
		resource     Resource
	}{
		{"no area", "read", incomplete},
		{"unknown attribute", "read", unknown},
		{"store of somebody else", "personal.read", entry("PersonalStore", string(bob), "owner", string(anna))},
		{"feature of another area", "feature.manage", entry("Feature", "people.x@finance", "area", "sales")},
		{"credential of another owner", "secret.manage", entry("Secret", "k10/mail", "owner", "k11")},
		{"halt of another scope", "halt.order", entry("HaltScope", "installation", "scope", "tool")},
		{"halt of another area", "halt.order", entry("HaltScope", "area/finance", "scope", "area", "area", "sales")},
		{"halt of an area nobody names", "halt.order", entry("HaltScope", "area/finance", "scope", "area")},
		{"evidence of another area", "audit.read", entry("AuditScope", "finance", "area", "sales")},
		{"costs of another area", "cost.read", entry("CostScope", "finance", "area", "sales")},
		{"data requests of another area", "privacy.manage", entry("PrivacyScope", "finance", "area", "sales")},
		{"rule documents of another area", "rule.read", entry("RuleSet", "finance", "area", "sales")},
		{"agents of another area", "identity.read", entry("IdentityScope", "finance", "area", "sales")},
		{"use of knowledge elsewhere", "knowledge.manage", entry("KnowledgeScope", "area/finance", "area", "sales")},
		{"routing in an area nobody names", "model.manage", entry("ModelCatalogue", "area/finance")},
		{"all models as those of an area", "model.manage", entry("ModelCatalogue", "installation", "area", "sales")},
	} {
		t.Run(test.name, func(t *testing.T) {
			world := newWorld(t)
			resources := []Resource{test.resource}
			if test.action == "read" {
				resources = []Resource{document("doc-1"), test.resource}
			}
			question := Question{Action: test.action, Batch: len(resources) > 1, Resources: resources}
			_, err := world.engine.Decide(t.Context(), callOf(anna), question)
			var fault *Misunderstood
			if !errors.As(err, &fault) || fault.Resource != len(resources)-1 || fault.Reason == "" {
				t.Errorf("error %v", err)
			}
			if len(world.asked)+len(world.recorded) != 0 {
				t.Error("K02 or K13 was asked about a question K03 does not understand")
			}
		})
	}
}

// absence is a target that a manager may read only about their own reports.
func absence(owner wire.Pseudonym) Resource {
	return Resource{Type: "Target", ID: "absence-" + string(owner), Attributes: map[string]any{
		"area": "sales", "data_class": "internal", "kind": "absence", "owner": string(owner),
	}}
}

func TestRulesLearnAboutOtherPeople(t *testing.T) {
	world := newWorld(t)
	stranger := wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp49")
	decision := world.decide(callOf(clara), reading(absence(anna), absence(bob), absence(stranger), absence(anna)))
	var allowed []bool
	for _, finding := range decision.Findings {
		allowed = append(allowed, finding.Allowed)
	}
	if !slices.Equal(allowed, []bool{true, false, false, true}) {
		t.Errorf("results %v", allowed)
	}
	if !slices.Contains(world.asked, stranger) || len(world.alarms) != 0 {
		t.Errorf("asked about %v, alarms %v", world.asked, world.alarms)
	}
	world.noFacts = errors.New("K02 is gone")
	_, err := world.engine.Decide(t.Context(), callOf(clara), reading(absence(anna)))
	if !errors.Is(err, world.noFacts) {
		t.Errorf("error %v", err)
	}
}

func TestRuleAboutSomebodyUnknownDeniesAndAlarms(t *testing.T) {
	world := newWorld(t, oneRule(t, `forbid (principal, action, resource is Mycelvion::Target)
		when { resource has owner && resource.owner has manager && resource.owner.manager has manager &&
		       resource.owner.manager.manager.state == "suspended" };`))
	leader := wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp48")
	world.people[clara].Manager = leader
	calendar := absence(anna)
	calendar.Attributes["kind"] = "directory"
	question := reading(calendar)
	finding := world.decide(callOf(bob), question).Findings[0]
	if finding.Allowed || finding.Reason != RuleError || !slices.Equal(finding.Rules, []string{"sales.one"}) {
		t.Errorf("finding %+v", finding)
	}
	if !slices.Equal(world.alarms, []string{"sales.one"}) {
		t.Errorf("alarms %v", world.alarms)
	}
	// Bob first, then anna, clara and the leader as far as the rule looks.
	if !slices.Equal(world.asked, []wire.Pseudonym{bob, anna, clara, leader}) {
		t.Errorf("asked about %v", world.asked)
	}
	clone := *world.people[clara]
	clone.ID, clone.Manager = leader, ""
	world.people[leader] = &clone
	if finding := world.decide(callOf(bob), question).Findings[0]; !finding.Allowed {
		t.Errorf("finding with everybody known %+v", finding)
	}
}

func TestDataClassOfTheQuestionComesFirst(t *testing.T) {
	world := newWorld(t, oneRule(t, `forbid (principal, action, resource)
		when { context has data_class && context.data_class == "confidential" };`))
	plain, sensitive := reading(document("doc-1")), reading(document("doc-1"))
	sensitive.Resources[0].Attributes["data_class"] = "confidential"
	for _, test := range []struct {
		name     string
		question Question
		class    string
		allowed  bool
	}{
		{"class of the resource", plain, "", true},
		{"higher class of the resource", sensitive, "", false},
		{"higher class of the question", plain, "confidential", false},
	} {
		test.question.DataClass = test.class
		if finding := world.decide(callOf(anna), test.question).Findings[0]; finding.Allowed != test.allowed {
			t.Errorf("%s: %+v", test.name, finding)
		}
	}
}
