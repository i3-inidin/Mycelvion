// Stand-ins for what the administration asks, for all tests of this package.

package lifecycle

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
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
	// absences is the only operator feature here.
	absences = "people.manager-absence-read"
)

// world is a store in memory that also decides, proves, signs, and stands for the other instances.
type world struct {
	t        *testing.T
	admin    *Administration
	versions []Version
	steps    []Step
	// order has what an activation asked for, in this order.
	order []string
	// report is that about every set.
	report *Report
	// on are the operator features that are on in every area.
	on []string
	// lost are the last versions of sets of which only the evidence chain knows.
	lost map[string]Version
	// disputed are the sets about which the evidence chain says something else.
	disputed map[string]Dispute
	// The failures of each dependency.
	noStore, noEvidence, noProof, noDecision, noRules, noInstances, noConfirmation, noSignature error
}

// newWorld returns an administration without any policy set of an area.
func newWorld(t *testing.T) *world {
	t.Helper()
	product, err := policy.ReadShipped()
	if err != nil {
		t.Fatal(err)
	}
	checker, err := NewChecker(product, []string{absences})
	if err != nil {
		t.Fatal(err)
	}
	made := &world{t: t}
	made.admin = &Administration{
		Shipped: product, Checker: checker, Decider: made, Rules: made, Switches: made, Store: made, Evidence: made,
		Proofs: made, Instances: made, Signer: made,
	}
	return made
}

// On implements policy.Switches.
func (w *world) On(wire.Area) []string {
	return w.on
}

// InForce implements decision.Rules.
func (w *world) InForce(area wire.Area) (*policy.Combination, error) {
	versions, err := w.Active(w.t.Context(), area)
	if err = errors.Join(err, w.noRules); err != nil {
		return nil, err
	}
	sets, err := w.admin.Checker.With(versions)
	if err != nil {
		return nil, err
	}
	return sets.Apply(w.on)
}

// Shipped implements decision.Rules.
func (w *world) Shipped() (*policy.Combination, error) {
	sets, err := w.admin.Checker.With(nil)
	if err != nil {
		return nil, err
	}
	return sets.Apply(nil)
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
	for index, version := range w.versions {
		if step.Change.Switches() && version.Set == set && version.State == Active {
			w.versions[index].State = Superseded
		}
	}
	w.versions = slices.DeleteFunc(w.versions, func(version Version) bool {
		return version.Set == set && version.Number == step.Version.Number
	})
	w.versions = append([]Version{step.Version}, w.versions...)
	return nil
}

// Report implements Store.
func (w *world) Report(context.Context, string) (*Report, error) {
	return w.report, w.noStore
}

// of returns the versions of a set, newest first.
func (w *world) of(set string) []Version {
	found := slices.DeleteFunc(slices.Clone(w.versions), func(version Version) bool { return version.Set != set })
	slices.SortFunc(found, func(a, b Version) int { return b.Number - a.Number })
	return found
}

// RecordStep implements Evidence.
func (w *world) RecordStep(context.Context, Step) (wire.EvidenceRef, error) {
	w.order = append(w.order, "prove")
	return wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("entry"))}, w.noEvidence
}

// Approved implements Proofs.
func (w *world) Approved(_ context.Context, version Version) error {
	return errors.Join(w.noProof, version.Intact())
}

// Last implements Proofs.
func (w *world) Last(_ context.Context, set string) (wire.Area, int, error) {
	return w.lost[set].Area, w.lost[set].Number, w.noProof
}

// Proven implements Proofs.
func (w *world) Proven(
	ctx context.Context, area wire.Area, stored Stored,
) ([]Version, map[string]Dispute, error) {
	versions, err := stored(ctx, area)
	if err = errors.Join(w.noProof, err); err != nil {
		return nil, nil, err
	}
	return slices.DeleteFunc(versions, func(version Version) bool {
		_, is := w.disputed[version.Set]
		return is
	}), maps.Clone(w.disputed), nil
}

// Prepare implements Instances.
func (w *world) Prepare(_ context.Context, set string, number int) (string, error) {
	w.order = append(w.order, "prepare")
	return fmt.Sprintf("%s %d", set, number), w.noInstances
}

// Confirm implements Instances.
func (w *world) Confirm(_ context.Context, preparation string) error {
	w.order = append(w.order, "confirm "+preparation)
	return w.noConfirmation
}

// Release implements Instances.
func (w *world) Release(_ context.Context, preparation string) error {
	w.order = append(w.order, "release "+preparation)
	return nil
}

// Settle implements Instances.
func (w *world) Settle(context.Context) {
	w.order = append(w.order, "settle")
}

// Sign implements Signer. The signature is the statement itself.
func (w *world) Sign(_ context.Context, statement []byte) (jsontext.Value, error) {
	w.order = append(w.order, "sign")
	return jsontext.Value(statement), w.noSignature
}

// Verify implements Signer.
func (w *world) Verify(_ context.Context, statement []byte, signature jsontext.Value) error {
	if string(statement) != string(signature) {
		return errors.New("another signature")
	}
	return nil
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

// stored is a version that has passed its checks.
func (w *world) stored(content Content, number int, state State) Version {
	w.t.Helper()
	hash, err := content.Digest()
	if err != nil {
		w.t.Fatal(err)
	}
	return Version{
		Content: content, Tier: policy.Area, Number: number, State: state, Hash: hash,
		ProposedBy: dora, ApprovedBy: gina,
	}
}

// activate lets dora change the rules of the area sales.
func (w *world) activate(set string, number int, change Change) (*Version, error) {
	w.order = nil
	return w.admin.Activate(w.t.Context(), by(dora), set, number, change)
}

// states returns the states of the versions of a set, newest first.
func (w *world) states(set string) []State {
	var found []State
	for _, version := range w.of(set) {
		found = append(found, version.State)
	}
	return found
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
