// Stand-ins for what the administration asks, for all tests of this package.

package lifecycle

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

const (
	// dora and gina administer policies, bob does not.
	dora wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	gina wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
	bob  wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp43"

	// readers lets a group read, and has an example of the contract's entities that shows it.
	readers = `@id("sales.read") @reason("test")
permit (principal, action == Mycelvion::Action::"read", resource is Mycelvion::Document)
when { principal in Mycelvion::Group::"sales-team" };`
)

// world is a store in memory that also decides, proves and remembers.
type world struct {
	t        *testing.T
	admin    *Administration
	versions []Version
	steps    []Step
	// The failures of each dependency.
	noStore, noEvidence, noDecision error
}

// newWorld returns an administration without any policy set of an area.
func newWorld(t *testing.T) *world {
	t.Helper()
	product, err := policy.ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	checker, err := NewChecker(product)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := product.Combine(nil, noFeature)
	if err != nil {
		t.Fatal(err)
	}
	made := &world{t: t}
	made.admin = &Administration{
		Shipped: product, Checker: checker, Decider: made, Rules: policy.Everywhere{Rules: rules}, Store: made,
		Evidence: made,
	}
	return made
}

// Decide implements Decider like the shipped rules: administrators may do everything in the area of
// their token, and nobody approves alone.
func (w *world) Decide(_ context.Context, call callctx.Call, asked decision.Question) (decision.Decision, error) {
	made := decision.Decision{Findings: make([]decision.Finding, len(asked.Resources))}
	for index, resource := range asked.Resources {
		alone := asked.Action == toApprove && (asked.SecondPerson == nil || !*asked.SecondPerson)
		made.Findings[index].Allowed = call.Token.Subject != bob && !alone &&
			resource.Attributes["area"] == string(call.Token.Area)
	}
	return made, w.noDecision
}

// InArea implements Store.
func (w *world) InArea(_ context.Context, area wire.Area) ([]Version, error) {
	found := []Version{}
	for _, version := range w.versions {
		if version.Area == area {
			found = append(found, version)
		}
	}
	return found, w.noStore
}

// Active implements Store.
func (w *world) Active(ctx context.Context, area wire.Area) ([]Version, error) {
	all, err := w.InArea(ctx, area)
	return slices.DeleteFunc(all, func(version Version) bool { return version.State != Active }), err
}

// Find implements Store.
func (w *world) Find(_ context.Context, set string, number int) (*Version, error) {
	return find(w.of(set), number), w.noStore
}

// Change implements Store.
func (w *world) Change(
	ctx context.Context, set string, decide func(ctx context.Context, known []Version) (Step, error),
) error {
	step, err := decide(ctx, w.of(set))
	if err != nil {
		return err
	}
	w.steps = append(w.steps, step)
	w.versions = slices.DeleteFunc(w.versions, func(version Version) bool {
		return version.Set == set && version.Number == step.Version.Number
	})
	w.versions = append([]Version{step.Version}, w.versions...)
	return nil
}

// of returns the versions of a set, newest first.
func (w *world) of(set string) []Version {
	found := slices.DeleteFunc(slices.Clone(w.versions), func(version Version) bool { return version.Set != set })
	slices.SortFunc(found, func(a, b Version) int { return b.Number - a.Number })
	return found
}

// RecordStep implements Evidence.
func (w *world) RecordStep(context.Context, Step) (wire.EvidenceRef, error) {
	return wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("entry"))}, w.noEvidence
}

// by returns a call of a person in the area sales.
func by(person wire.Pseudonym) callctx.Call {
	call := callctx.NewCall("operations")
	call.Token = &callctx.Token{Subject: person, Area: "sales"}
	return call
}

// proposal returns a set that passes its checks.
func proposal() Content {
	return Content{
		Set: "sales", Area: "sales", Policies: readers, Disabled: []string{"default.read.source-rights-groups"},
		Tests: []policy.Example{{
			Name: "a member of the team reads", Expected: policy.Allow, Principal: `Person::"p-anna"`, Action: "read",
			Resource: `Document::"doc-offer"`, Context: circumstances,
		}},
	}
}

// circumstances is the context of a person who asks in the area sales.
var circumstances = jsontext.Value(`{"area": {"__entity": {"type": "Mycelvion::Area", "id": "sales"}},
  "purpose": {"__entity": {"type": "Mycelvion::Purpose", "id": "answer-question"}},
  "path": "f", "data_class": "confidential", "autonomy": "person"}`)

// reject lets somebody of the area sales end a version of a set.
func (w *world) reject(person wire.Pseudonym, set string, number int) error {
	_, err := w.admin.Reject(w.t.Context(), by(person), set, Verdict{Number: number, Justification: "not needed"})
	return err
}

// propose lets dora propose a set, which must work.
func (w *world) propose(content Content) Version {
	w.t.Helper()
	version, err := w.admin.Propose(w.t.Context(), by(dora), content)
	if err != nil {
		w.t.Fatal(err)
	}
	return *version
}
