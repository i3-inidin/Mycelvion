// Tests of an area that halts, because its policy sets are not those of the evidence chain: its administrators
// see what is wrong, and put it right.

package lifecycle

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/decision"
)

// strict returns a set that forbids what the test of the proposal expects, so both cannot be in force.
func strict() Content {
	content := proposal()
	content.Set, content.Disabled, content.Tests = "strict", nil, nil
	content.Policies = `@id("strict.none") @reason("test") forbid (principal, action, resource);`
	return content
}

// contradict lets the area halt, because the evidence chain has version 2 of these sets in force and not the
// first one, or none at all in the store.
func (w *world) contradict(sets ...string) {
	w.noRules, w.disputed = fmt.Errorf("%w: %w", decision.ErrOutdated, ErrUnproven), map[string]Dispute{}
	for _, set := range sets {
		w.disputed[set] = Dispute{
			Why: errors.New("version 2 is in force"), Stored: active(w.of(set)), Proven: 2,
			Hash: wire.SHA256([]byte(set)),
		}
	}
}

func TestReadersLearnWhatTheEvidenceChainHas(t *testing.T) {
	world := newWorld(t)
	world.versions = []Version{
		world.stored(strict(), 1, Active), world.stored(proposal(), 2, Superseded), world.stored(proposal(), 1, Active),
	}
	world.contradict("sales", "lost")
	found, err := world.admin.List(t.Context(), by(gina), "")
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		set      string
		number   int
		state    State
		disputed bool
	}
	var rows []row
	for _, version := range found {
		if version.Tier == "area" {
			rows = append(rows, row{version.Set, version.Number, version.State, version.Disputed != ""})
		}
	}
	expected := []row{
		{"lost", 2, Active, true}, {"sales", 2, Superseded, false}, {"sales", 1, Active, true},
		{"strict", 1, Active, false},
	}
	if !slices.Equal(rows, expected) {
		t.Errorf("the list has %+v", rows)
	}
	if lost := found[2]; lost.Area != "sales" || lost.Hash != world.disputed["lost"].Hash {
		t.Errorf("the version of which only the chain knows is %+v", lost)
	}
	for number, expected := range map[int]string{1: "version 2 is in force", 2: ""} {
		if version, err := world.admin.Get(t.Context(), by(gina), "sales", number); err != nil ||
			version.Disputed != expected {
			t.Errorf("version %d: %+v, %v", number, version, err)
		}
	}
	if _, err := world.admin.Get(t.Context(), by(gina), "lost", 2); !errors.Is(err, ErrUnknown) {
		t.Errorf("the content of a version that is lost: %v", err)
	}
}

// Every step has its entry. It names no rules as long as another set is wrong, because the area goes on halting.
func TestAnAreaIsPutRightOneSetAfterTheOther(t *testing.T) {
	world := newWorld(t)
	world.versions = []Version{
		world.stored(proposal(), 2, Superseded), world.stored(proposal(), 1, Active), world.stored(strict(), 1, Active),
	}
	world.contradict("sales", "strict")
	if _, err := world.activate("sales", 2, ToRollBack); err != nil {
		t.Fatal(err)
	}

	delete(world.disputed, "sales")
	content := strict()
	content.Policies, content.BasedOn = "", 1
	next := world.propose(content)
	if _, err := world.admin.Approve(t.Context(), by(gina), "strict", Verdict{Number: next.Number}); err != nil {
		t.Fatal(err)
	}
	if _, err := world.activate("strict", next.Number, ToActivate); err != nil {
		t.Fatal(err)
	}
	world.noRules = nil
	rules, err := world.InForce("sales")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, step := range world.steps {
		names = append(names, step.PolicyVersion)
	}
	if !slices.Equal(names, []string{"", "", "", rules.Version}) {
		t.Errorf("the entries name the rules %q", names)
	}
	if states := world.states("sales"); !slices.Equal(states, []State{Active, Superseded}) {
		t.Errorf("the versions of the first set are %v", states)
	}
}
