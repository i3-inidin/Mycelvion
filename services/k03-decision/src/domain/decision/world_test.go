// Stand-ins for what the engine asks, for all tests of this package.

package decision

import (
	"context"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/catalogue"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

const (
	anna  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	bob   wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
	clara wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp43"
	agent wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp44"
	front wire.Pseudonym = "sa-01h2xcejqtf2nbrexx3vqjhp45"
)

// proof is the place in the evidence chain that every decision gets here.
var proof = wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("entry"))}

// world answers for K02, K04, K13, K14 and the policies, and remembers what it was asked. It has versions
// in shadow mode only for the area sales with the rules in force there.
type world struct {
	t      testing.TB
	engine *Engine

	people map[wire.Pseudonym]*facts.Principal
	// acting is what K02 says about any agent and any claims.
	acting   facts.Acting
	admitted map[facts.Registered]facts.Admission
	shadows  []Shadow
	// The failures of each dependency.
	noRules, noFacts, noAgents, noRegistry, halted, noEvidence error

	asked    []wire.Pseudonym
	named    []facts.Instance
	claimed  []facts.Claims
	wanted   []facts.Registered
	halts    [][]string
	recorded []Decision
	alarms   []string
	since    time.Time
}

// newWorld has the shipped policies plus sets of an area, a model that is admitted in the area sales up
// to internal content, and three active people: clara leads anna, and bob is in no group.
func newWorld(t testing.TB, area ...*policy.Set) *world {
	t.Helper()
	product, err := policy.ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	rules := combine(t, product, area...)
	catalogues, err := catalogue.ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	made := &world{t: t, since: time.Now(), people: map[wire.Pseudonym]*facts.Principal{
		anna:  {ID: anna, State: "active", Areas: []string{"sales"}, Groups: []string{"g-team"}, Manager: clara},
		bob:   {ID: bob, State: "active", Areas: []string{"sales"}},
		clara: {ID: clara, State: "active", Areas: []string{"sales"}, Groups: []string{"policy-admins"}},
	}}
	made.admitted = map[facts.Registered]facts.Admission{
		{Kind: "model", Subject: "large-3", Area: "sales"}: {
			Admitted: true, DataClasses: []string{"public", "internal"},
		},
	}
	made.engine = &Engine{
		Schema: product.Schema, Catalogues: catalogues, Rules: inForce{made, rules}, Facts: made, Agents: made,
		Admissions: made, Halts: made, Evidence: made, Alarm: made.alarm, Comparer: NewComparer(made, made),
	}
	return made
}

// combine returns the rules of an area with these sets while every operator feature is on.
func combine(t testing.TB, product *policy.Shipped, area ...*policy.Set) *policy.Combination {
	t.Helper()
	sets, err := product.With(area...)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := sets.Apply(sets.Features)
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// Beside implements Shadows.
func (w *world) Beside(area wire.Area, inForce string) []Shadow {
	if rules, err := w.engine.Rules.InForce("sales"); err != nil || area != "sales" || inForce != rules.Version {
		return nil
	}
	return w.shadows
}

// inForce implements Rules.
type inForce struct {
	world *world
	rules *policy.Combination
}

func (i inForce) InForce(wire.Area) (*policy.Combination, error) {
	return i.rules, i.world.noRules
}

// Shipped implements Rules.
func (i inForce) Shipped() (*policy.Combination, error) {
	product, err := policy.ReadShipped()
	if err != nil {
		return nil, err
	}
	return combine(i.world.t, product), nil
}

// About implements Facts.
func (w *world) About(_ context.Context, ids ...wire.Pseudonym) (facts.Answer, error) {
	w.asked = append(w.asked, ids...)
	answer := facts.Answer{Principals: map[wire.Pseudonym]*facts.Principal{}, Asked: w.since}
	for _, id := range ids {
		if found := w.people[id]; found != nil {
			answer.Principals[id] = found
		}
	}
	return answer, w.noFacts
}

// Acting implements Agents.
func (w *world) Acting(_ context.Context, named facts.Instance, claims facts.Claims) (facts.Acting, error) {
	w.named, w.claimed = append(w.named, named), append(w.claimed, claims)
	found := w.acting
	found.Asked = w.since
	return found, w.noAgents
}

// Of implements Admissions.
func (w *world) Of(
	_ context.Context, things ...facts.Registered,
) (map[facts.Registered]facts.Admission, error) {
	w.wanted = append(w.wanted, things...)
	return w.admitted, w.noRegistry
}

// Check implements Halts.
func (w *world) Check(_ callctx.Call, actionTypes ...string) error {
	w.halts = append(w.halts, actionTypes)
	return w.halted
}

// Record implements Evidence.
func (w *world) Record(_ context.Context, decision Decision) (wire.EvidenceRef, error) {
	if w.noEvidence != nil {
		return wire.EvidenceRef{}, w.noEvidence
	}
	w.recorded = append(w.recorded, decision)
	return proof, nil
}

// alarm implements Alarm.
func (w *world) alarm(_ context.Context, fault policy.Fault, _ string) {
	w.alarms = append(w.alarms, fault.Rule)
}

// callOf returns a call of K09 for a person in the area sales, who signed in a minute ago.
func callOf(subject wire.Pseudonym) callctx.Call {
	call := callctx.NewCall("answer-question")
	call.Caller = "k09"
	now := time.Now()
	call.Token = &callctx.Token{
		Subject: subject, Area: "sales", AuthTime: now.Add(-time.Minute).Unix(), IssuedAt: now.Unix(),
		Expires: now.Add(5 * time.Minute).Unix(), ID: wire.NewID(),
	}
	return call
}

// document returns a document of the area sales that the group of anna may read.
func document(id string) Resource {
	return Resource{Type: "Document", ID: id, Attributes: map[string]any{
		"area": "sales", "data_class": "internal", "source": "files",
		"readers": []any{"g-team"}, "reader_persons": []any{},
	}}
}

// models asks whether models of the EU may get content of a data class.
func models(class string, ids ...string) Question {
	resources := make([]Resource, len(ids))
	for index, id := range ids {
		resources[index] = Resource{Type: "Model", ID: id, Attributes: map[string]any{
			"data_classes": []any{"public", "internal", "confidential"}, "location": "eu",
		}}
	}
	return Question{Action: "model.use", Batch: len(ids) > 1, DataClass: class, Resources: resources}
}

// reading asks whether documents may be read.
func reading(resources ...Resource) Question {
	return Question{Action: "read", Batch: len(resources) > 1, Resources: resources}
}

// decide asks the engine and fails the test on an error. The helpers that return both call and question fit.
func (w *world) decide(call callctx.Call, question Question) Decision {
	w.t.Helper()
	decision, err := w.engine.Decide(w.t.Context(), call, question)
	if err != nil {
		w.t.Fatal(err)
	}
	return decision
}

// oneRule returns a set of the area sales with one rule.
func oneRule(t *testing.T, rule string) *policy.Set {
	t.Helper()
	product, err := policy.ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	rules, err := product.Schema.ReadRules("sales", policy.Area, []byte(`@id("sales.one") @reason("test") `+rule))
	if err != nil {
		t.Fatal(err)
	}
	return &policy.Set{Name: "sales", Tier: policy.Area, Version: 1, Hash: wire.SHA256([]byte(rule)), Rules: rules}
}
