// Tests of the way of a policy set: who may do what, in which state, and with which proof.

package lifecycle

import (
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/policy"
)

func TestProposalOfOneAndApprovalOfAnother(t *testing.T) {
	world := newWorld(t)
	proposed := world.propose(proposal())
	if proposed.Number != 1 || proposed.State != Proposed || proposed.ProposedBy != dora {
		t.Errorf("proposed %+v", proposed)
	}
	verdict := Verdict{Number: 1, Justification: "read and understood"}
	if _, err := world.admin.Approve(t.Context(), by(dora), "sales", verdict); !errors.Is(err, ErrSecondPerson) {
		t.Errorf("the proposer approves: %v", err)
	}
	approved, err := world.admin.Approve(t.Context(), by(gina), "sales", verdict)
	if err != nil {
		t.Fatal(err)
	}
	if approved.State != Approved || approved.ApprovedBy != gina || approved.Justification != verdict.Justification ||
		approved.Hash != proposed.Hash {
		t.Errorf("approved %+v", approved)
	}
	if _, err := world.admin.Approve(t.Context(), by(gina), "sales", verdict); !errors.Is(err, ErrState) {
		t.Errorf("approved twice: %v", err)
	}
}

func TestEveryStepIsKeptWithItsEntry(t *testing.T) {
	world := newWorld(t)
	world.propose(proposal())
	if _, err := world.admin.Approve(t.Context(), by(gina), "sales", Verdict{Number: 1}); err != nil {
		t.Fatal(err)
	}
	if err := world.reject(gina, "sales", 1); err != nil {
		t.Fatal(err)
	}
	var changes []Change
	for _, step := range world.steps {
		changes = append(changes, step.Change)
		if step.PolicyVersion == "" || step.Version.Changed.IsZero() || step.Version.Evidence.Sequence != 7 {
			t.Errorf("step %+v", step)
		}
	}
	if !slices.Equal(changes, []Change{ToPropose, ToApprove, ToReject}) {
		t.Errorf("steps %v", changes)
	}
}

func TestVersionEndsBeforeItIsActive(t *testing.T) {
	world := newWorld(t)
	for number, person := range []wire.Pseudonym{dora, gina} {
		world.propose(proposal())
		if err := world.reject(person, "sales", number+1); err != nil {
			t.Fatal(err)
		}
		if ended := world.versions[0]; ended.State != Rejected || ended.Justification == "" {
			t.Errorf("version %+v", ended)
		}
		if err := world.reject(person, "sales", number+1); !errors.Is(err, ErrState) {
			t.Errorf("a version ends twice: %v", err)
		}
	}
	world.propose(proposal())
	world.versions[0].State = Active
	if err := world.reject(gina, "sales", 3); !errors.Is(err, ErrState) {
		t.Errorf("an active version can be rejected: %v", err)
	}
	if err := world.reject(bob, "sales", 3); !errors.Is(err, ErrDenied) {
		t.Errorf("somebody without the right: %v", err)
	}
}

func TestProposalNamesTheVersionItReplaces(t *testing.T) {
	world := newWorld(t)
	first := world.propose(proposal())
	world.versions[0].State = Active
	content := proposal()
	if _, err := world.admin.Propose(t.Context(), by(dora), content); !errors.Is(err, ErrVersion) {
		t.Errorf("a proposal that names no version: %v", err)
	}
	content.BasedOn = first.Number
	if second := world.propose(content); second.Number != 2 {
		t.Errorf("the next version is %d", second.Number)
	}
	content.BasedOn = 2
	if _, err := world.admin.Propose(t.Context(), by(dora), content); !errors.Is(err, ErrVersion) {
		t.Errorf("a proposal on top of another proposal: %v", err)
	}
}

// The store can lose versions, e.g. with an older copy of the database. Others go on naming them by their
// numbers, and a name still belongs to its area.
func TestTheEvidenceChainKnowsTheNumbersInUse(t *testing.T) {
	world := newWorld(t)
	world.lost = map[string]Version{"sales": {Content: Content{Area: "sales"}, Number: 4}}
	if next := world.propose(proposal()); next.Number != 5 {
		t.Errorf("the next version is %d", next.Number)
	}
	if next := world.propose(proposal()); next.Number != 6 {
		t.Errorf("the version after it is %d", next.Number)
	}
	world = newWorld(t)
	world.lost = map[string]Version{"sales": {Content: Content{Area: "support"}, Number: 1}}
	var flaws Flaws
	if _, err := world.admin.Propose(t.Context(), by(dora), proposal()); !errors.As(err, &flaws) {
		t.Errorf("the name of a set of another area: %v", err)
	}
}

// How a version stands is not certain while its area halts. The shipped sets do not come from the store.
func TestNobodyLearnsTheStateInAnAreaThatHalts(t *testing.T) {
	world := newWorld(t)
	world.versions = []Version{world.stored(proposal(), 1, Active)}
	if found, err := world.admin.State(t.Context(), "sales", 1); err != nil || found.State != Active {
		t.Errorf("the state is %+v, %v", found, err)
	}
	if _, err := world.admin.State(t.Context(), "sales", 2); !errors.Is(err, ErrUnknown) {
		t.Errorf("a version that is absent: %v", err)
	}
	world.noRules = ErrUnproven
	if _, err := world.admin.State(t.Context(), "sales", 1); !errors.Is(err, ErrUnproven) {
		t.Errorf("in an area that halts: %v", err)
	}
	if _, err := world.admin.State(t.Context(), "default", world.admin.Shipped.Default.Version); err != nil {
		t.Errorf("a shipped set: %v", err)
	}
}

// Nobody learns about the sets of another area, not even that a name is taken before they may propose.
func TestAreasStayApart(t *testing.T) {
	world := newWorld(t)
	foreign := proposal()
	foreign.Set, foreign.Area = "desk", "support"
	world.versions = []Version{{Content: foreign, Number: 1, State: Proposed, ProposedBy: gina}}
	calls := map[string]func() error{
		"reads": func() error { _, err := world.admin.Get(t.Context(), by(dora), "desk", 1); return err },
		"approves": func() error {
			_, err := world.admin.Approve(t.Context(), by(dora), "desk", Verdict{Number: 1})
			return err
		},
		"rejects": func() error { return world.reject(gina, "desk", 1) },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, ErrUnknown) {
			t.Errorf("somebody of another area %s it: %v", name, err)
		}
	}
	if _, err := world.admin.Propose(t.Context(), by(dora), foreign); !errors.Is(err, ErrDenied) {
		t.Errorf("a proposal for another area: %v", err)
	}
	foreign.Area, foreign.Policies, foreign.Tests = "sales", "", nil
	var flaws Flaws
	if _, err := world.admin.Propose(t.Context(), by(dora), foreign); !errors.As(err, &flaws) {
		t.Errorf("the name of a set of another area: %v", err)
	}
}

func TestReadersSeeTheShippedSetsAndThoseOfTheirArea(t *testing.T) {
	world := newWorld(t)
	world.propose(proposal())
	found, err := world.admin.List(t.Context(), by(gina), "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, version := range found {
		names = append(names, version.Set)
	}
	if !slices.Equal(names, []string{"baseline", "default", "sales"}) {
		t.Errorf("sets %v", names)
	}
	baseline, err := world.admin.Get(t.Context(), by(gina), "baseline", found[0].Number)
	if err != nil || baseline.Policies == "" || baseline.Tier != policy.Baseline || len(baseline.Entities) == 0 {
		t.Errorf("baseline %+v, %v", baseline, err)
	}
	if _, err := world.admin.List(t.Context(), by(gina), "support"); !errors.Is(err, ErrDenied) {
		t.Errorf("the sets of another area: %v", err)
	}
	if _, err := world.admin.Get(t.Context(), by(bob), "sales", 9); !errors.Is(err, ErrDenied) {
		t.Errorf("somebody without the right learns that there is no version 9: %v", err)
	}
}

// Without the entry in the evidence chain, or without an answer to who may, nothing changes.
func TestFailureOfANeighbourChangesNothing(t *testing.T) {
	broken := errors.New("does not answer")
	for name, set := range map[string]func(world *world){
		"evidence": func(world *world) { world.noEvidence = broken },
		"numbers":  func(world *world) { world.noProof = broken },
		"rights":   func(world *world) { world.noDecision = broken },
		"store":    func(world *world) { world.noStore = broken },
	} {
		world := newWorld(t)
		set(world)
		if _, err := world.admin.Propose(t.Context(), by(dora), proposal()); !errors.Is(err, broken) {
			t.Errorf("%s: %v", name, err)
		}
		if len(world.versions) != 0 {
			t.Errorf("%s: the version is stored", name)
		}
	}
}
