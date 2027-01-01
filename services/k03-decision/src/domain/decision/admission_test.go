// Tests of step 5: a model may be used only where, and for what, K04 has admitted it.

package decision

import (
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
)

func TestAdmittedModelMayBeUsed(t *testing.T) {
	world := newWorld(t)
	finding := world.decide(callOf(anna), models("internal", "large-3")).Findings[0]
	if !finding.Allowed || !slices.Equal(finding.Rules, []string{"default.model.use"}) {
		t.Errorf("finding %+v", finding)
	}
}

func TestAdmissionHoldsForAreaAndDataClass(t *testing.T) {
	large := facts.Registered{Kind: "model", Subject: "large-3", Area: "sales"}
	for name, test := range map[string]struct {
		class  string
		change func(models map[facts.Registered]facts.Admission)
	}{
		"content above the admission": {"confidential", nil},
		"no data class":               {"", nil},
		"admitted elsewhere": {"internal", func(models map[facts.Registered]facts.Admission) {
			elsewhere := large
			elsewhere.Area = "finance"
			models[elsewhere] = models[large]
			delete(models, large)
		}},
		"suspended": {"internal", func(models map[facts.Registered]facts.Admission) {
			models[large] = facts.Admission{DataClasses: []string{"internal"}}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			world := newWorld(t)
			if test.change != nil {
				test.change(world.admitted)
			}
			finding := world.decide(callOf(anna), models(test.class, "large-3")).Findings[0]
			if finding.Allowed || finding.Step != StepAdmission || finding.Reason != ModelNotAdmitted {
				t.Errorf("finding %+v", finding)
			}
		})
	}
}

// K10 asks about all models it could use at once.
func TestEveryModelOfAQuestionNeedsItsOwnAdmission(t *testing.T) {
	world := newWorld(t)
	decision := world.decide(callOf(anna), models("internal", "small-1", "large-3", "small-2"))
	var allowed []bool
	for _, finding := range decision.Findings {
		allowed = append(allowed, finding.Allowed)
	}
	if !slices.Equal(allowed, []bool{false, true, false}) {
		t.Errorf("findings %+v", decision.Findings)
	}
	if len(world.wanted) != 3 {
		t.Errorf("K04 was asked about %v", world.wanted)
	}
}

// The purpose limits what a model gets, although model and admission would take everything. Special data stays in the
// installation.
func TestThePurposeLimitsWhatAModelGets(t *testing.T) {
	classes := []string{"public", "internal", "confidential", "restricted", "personal-special"}
	large := facts.Registered{Kind: "model", Subject: "large-3", Area: "sales"}
	for _, id := range []string{
		"answer-question", "ingest", "act-on-behalf", "learn", "personal-memory", "audit", "compliance-attestation",
		"customer-service", "operations",
	} {
		world := newWorld(t)
		world.admitted[large] = facts.Admission{Admitted: true, DataClasses: classes}
		purpose, known := world.engine.Catalogues.Purpose(id)
		if !known {
			t.Fatalf("the catalogue has no purpose %s", id)
		}
		call := callOf(anna)
		call.Caller, call.Purpose = "k10", id
		for _, class := range classes {
			for _, location := range []string{"eu", "local"} {
				asks := models(class, "large-3")
				asks.Resources[0].Attributes["location"] = location
				asks.Resources[0].Attributes["data_classes"] = []any{class}
				var denying []string
				if class == "personal-special" && location != "local" {
					denying = append(denying, "baseline.model.special-data-local")
				}
				if !slices.Contains(purpose.DataClasses, class) {
					denying = append(denying, "baseline.purpose.input-data-class")
				}
				finding := world.decide(call, asks).Findings[0]
				rules := slices.Sorted(slices.Values(finding.Rules))
				if finding.Allowed != (denying == nil) || (denying != nil && !slices.Equal(rules, denying)) {
					t.Errorf("%s data for %s in a model at %s: %+v", class, id, location, finding)
				}
			}
		}
	}
}

// What a person does without a model or an agent does not depend on the registry (K03 LLD 9).
func TestPeopleReadWithoutTheRegistry(t *testing.T) {
	world := newWorld(t)
	world.noRegistry = errors.New("not reachable")
	if finding := world.decide(callOf(anna), reading(document("doc-1"))).Findings[0]; !finding.Allowed {
		t.Errorf("finding %+v", finding)
	}
	if len(world.wanted) != 0 {
		t.Errorf("K04 was asked about %v", world.wanted)
	}
}

// The tests of agents ask models on the account of a component (K08 LLD 4.3). Nobody else may, and nothing else.
func TestOnlyComponentsAskModelsForTheTestsOfAgents(t *testing.T) {
	const builder = "s-k08"
	forbidden := []string{"baseline.purpose.agent-test"}
	for name, test := range map[string]struct {
		subject wire.Pseudonym
		purpose string
		asks    Question
		rules   []string
	}{
		"a component": {
			builder, "agent-test", models("internal", "large-3"), []string{"default.model.use"},
		},
		"a component that reads":    {builder, "agent-test", reading(document("doc-1")), forbidden},
		"a person":                  {anna, "agent-test", models("internal", "large-3"), forbidden},
		"the purpose of the caller": {builder, "system.agent-test", models("internal", "large-3"), nil},
	} {
		world := newWorld(t)
		world.people[builder] = &facts.Principal{ID: builder, State: "active", Areas: []string{"sales"}}
		call := callOf(test.subject)
		call.Caller, call.Purpose = "k10", test.purpose
		finding := world.decide(call, test.asks).Findings[0]
		if finding.Allowed != (name == "a component") || !slices.Equal(finding.Rules, test.rules) {
			t.Errorf("%s: %+v", name, finding)
		}
	}
}
