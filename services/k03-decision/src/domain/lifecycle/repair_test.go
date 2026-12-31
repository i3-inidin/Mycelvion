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

// active returns the number of the active version, or zero.
func active(known []Version) int {
	for _, version := range known {
		if version.State == Active {
			return version.Number
		}
	}
	return 0
}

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
		{"lost", 2, Active, true}, {"sales", 2, Superseded, true}, {"sales", 1, Active, true},
		{"strict", 1, Active, false},
	}
	if !slices.Equal(rows, expected) {
		t.Errorf("the list has %+v", rows)
	}
	if lost := found[2]; lost.Area != "sales" || lost.Hash != world.disputed["lost"].Hash {
		t.Errorf("the version of which only the chain knows is %+v", lost)
	}
	for number := range 2 {
		if version, err := world.admin.Get(t.Context(), by(gina), "sales", number+1); err != nil ||
			version.Disputed == "" {
			t.Errorf("version %d: %+v, %v", number+1, version, err)
		}
	}
	if version, err := world.admin.Get(t.Context(), by(gina), "strict", 1); err != nil || version.Disputed != "" {
		t.Errorf("a set that nobody disputes: %+v, %v", version, err)
	}
	if _, err := world.admin.Get(t.Context(), by(gina), "lost", 2); !errors.Is(err, ErrUnknown) {
		t.Errorf("the content of a version that is lost: %v", err)
	}
}

// inQuestion returns the numbers of the versions that are active and disputed.
func inQuestion(listed []Version) []int {
	var found []int
	for _, version := range listed {
		if version.Disputed != "" && version.State == Active {
			found = append(found, version.Number)
		}
	}
	return found
}

// The next version replaces that of the evidence chain, whether the store has an older one in force or none at
// all. Whoever names another one learns the right one. Nothing is based on a set that somebody made up.
func TestTheNextVersionIsBasedOnThatOfTheEvidenceChain(t *testing.T) {
	for name, test := range map[string]struct {
		stored []int
		proven int
		wrong  int
		says   string
	}{
		"an older copy":   {[]int{1}, 2, 1, "based_on must be 2, the version in force"},
		"nothing is left": {nil, 2, 0, "based_on must be 2, the version in force"},
		"a made-up set":   {[]int{7}, 0, 7, "no version is in force, so based_on must be absent"},
	} {
		t.Run(name, func(t *testing.T) {
			world, content := newWorld(t), proposal()
			for _, number := range test.stored {
				world.versions = append(world.versions, world.stored(proposal(), number, Active))
			}
			world.contradict("sales")
			dispute := world.disputed["sales"]
			dispute.Proven = test.proven
			world.disputed["sales"], world.lost = dispute, map[string]Version{"sales": {
				Content: Content{Area: "sales"}, Number: max(test.proven, 1),
			}}
			found, err := world.admin.List(t.Context(), by(gina), "")
			if err != nil {
				t.Fatal(err)
			}
			expected := test.stored
			if test.proven != 0 {
				expected = append([]int{test.proven}, expected...)
			}
			if rows := inQuestion(found); !slices.Equal(rows, expected) {
				t.Errorf("the list has %v instead of %v", rows, expected)
			}

			content.BasedOn = test.wrong
			if _, err := world.admin.Propose(t.Context(), by(dora), content); !errors.Is(err, ErrVersion) ||
				err.Error() != test.says {
				t.Errorf("a version based on another one: %v", err)
			}
			content.BasedOn = test.proven
			next := world.propose(content)
			if _, err := world.admin.Approve(t.Context(), by(gina), "sales", Verdict{Number: next.Number}); err != nil {
				t.Fatal(err)
			}
			if _, err := world.activate("sales", next.Number, ToActivate); err != nil {
				t.Error(err)
			}
		})
	}
}

// Every step has its entry. It names no rules as long as another set is wrong, because the area goes on halting.
func TestAnAreaIsPutRightOneSetAfterTheOther(t *testing.T) {
	world := newWorld(t)
	world.versions = []Version{
		world.stored(proposal(), 2, Superseded), world.stored(proposal(), 1, Active), world.stored(strict(), 1, Active),
	}
	world.contradict("sales", "strict")
	world.lost = map[string]Version{"strict": {Number: 2}}
	if _, err := world.activate("sales", 2, ToRollBack); err != nil {
		t.Fatal(err)
	}

	delete(world.disputed, "sales")
	content := strict()
	content.Policies, content.BasedOn = "", 2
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
