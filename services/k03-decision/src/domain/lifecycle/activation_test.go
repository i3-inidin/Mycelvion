// Tests of how a version comes into force: in which order, from which state, and only together with
// everything that has to happen before.

package lifecycle

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
)

func TestActivationGoesStepByStep(t *testing.T) {
	world := newWorld(t)
	world.versions, world.on = []Version{world.stored(proposal(), 1, Approved)}, []string{absences}
	before, err := world.InForce("sales")
	if err != nil {
		t.Fatal(err)
	}
	activated, err := world.activate("sales", 1, ToActivate)
	if err != nil {
		t.Fatal(err)
	}
	after, err := world.InForce("sales")
	if err != nil {
		t.Fatal(err)
	}
	statement := `{"area":"sales","hash":"` + string(activated.Hash) + `","set":"sales","version":1}`
	if activated.State != Active || string(activated.Signature) != statement || activated.Evidence.Sequence != 7 {
		t.Errorf("activated %+v", activated)
	}
	if !slices.Equal(world.order, []string{"prepare", "sign", "confirm sales 1", "prove", "settle"}) {
		t.Errorf("order %q", world.order)
	}
	step := world.steps[0]
	if step.Change != ToActivate || step.PolicyVersion != after.Version || step.PolicyVersion == before.Version {
		t.Errorf("step %s to %s, before %s, after %s", step.Change, step.PolicyVersion, before.Version, after.Version)
	}
}

func TestOnlyAVersionInTheRightStateTakesAStep(t *testing.T) {
	possible := map[Change][]State{
		ToShadow: {Approved}, ToActivate: {Approved, Shadow}, ToRollBack: {Superseded},
	}
	for change, from := range possible {
		for _, state := range []State{Proposed, Approved, Shadow, Active, Superseded, Rejected} {
			world := newWorld(t)
			world.versions = []Version{world.stored(proposal(), 1, state)}
			var expected error
			if !slices.Contains(from, state) {
				expected = ErrState
			}
			_, err := world.activate("sales", 1, change)
			if !errors.Is(err, expected) {
				t.Errorf("%s for a version that is %s: %v", change, state, err)
			}
			if err != nil && len(world.order) != 0 {
				t.Errorf("%s for a version that is %s: the instances were asked", change, state)
			}
		}
	}
}

func TestAVersionReplacesTheOneItIsBasedOn(t *testing.T) {
	world, next := newWorld(t), proposal()
	next.BasedOn = 1
	world.versions = []Version{
		world.stored(next, 3, Approved), world.stored(next, 2, Approved), world.stored(proposal(), 1, Active),
	}
	for _, step := range []struct {
		number int
		change Change
		// expected is the error, states the states afterwards, newest first.
		expected error
		states   []State
	}{
		{2, ToActivate, nil, []State{Approved, Active, Superseded}},
		{3, ToActivate, ErrVersion, []State{Approved, Active, Superseded}},
		{1, ToRollBack, nil, []State{Approved, Superseded, Active}},
		{3, ToActivate, nil, []State{Active, Superseded, Superseded}},
		{2, ToRollBack, nil, []State{Superseded, Active, Superseded}},
	} {
		if _, err := world.activate("sales", step.number, step.change); !errors.Is(err, step.expected) {
			t.Errorf("%s of version %d: %v", step.change, step.number, err)
		}
		if states := world.states("sales"); !slices.Equal(states, step.states) {
			t.Errorf("after the %s of version %d: %v", step.change, step.number, states)
		}
	}
}

// Whatever is missing for an activation, the rules stay as they are, and nobody waits any longer.
func TestFailedActivationChangesNothing(t *testing.T) {
	broken := errors.New("does not answer")
	for name, test := range map[string]struct {
		set func(world *world)
		// order is what was asked for until the failure.
		order string
	}{
		"rights":    {func(world *world) { world.noDecision = broken }, ""},
		"store":     {func(world *world) { world.noStore = broken }, ""},
		"approval":  {func(world *world) { world.noProof = broken }, ""},
		"instances": {func(world *world) { world.noInstances = broken }, "prepare"},
		"signature": {func(world *world) { world.noSignature = broken }, "prepare, sign, release sales 1"},
		"another instance": {func(world *world) { world.noConfirmation = broken },
			"prepare, sign, confirm sales 1, release sales 1"},
		"evidence": {func(world *world) { world.noEvidence = broken },
			"prepare, sign, confirm sales 1, prove, release sales 1"},
	} {
		world := newWorld(t)
		world.versions = []Version{world.stored(proposal(), 1, Approved)}
		test.set(world)
		if _, err := world.activate("sales", 1, ToActivate); !errors.Is(err, broken) {
			t.Errorf("%s: %v", name, err)
		}
		if order := strings.Join(world.order, ", "); order != test.order {
			t.Errorf("%s: %s", name, order)
		}
		if len(world.steps) != 0 || world.versions[0].State != Approved {
			t.Errorf("%s: the version is %s", name, world.versions[0].State)
		}
	}
}

// Between the proposal and the activation the other sets of the area can change.
func TestActivationRepeatsTheChecks(t *testing.T) {
	world, other := newWorld(t), proposal()
	other.Set, other.Disabled, other.Tests = "strict", nil, nil
	other.Policies = `@id("strict.none") @reason("test") forbid (principal, action, resource);`
	world.versions = []Version{world.stored(proposal(), 1, Approved), world.stored(other, 1, Active)}
	var flaws Flaws
	if _, err := world.activate("sales", 1, ToActivate); !errors.As(err, &flaws) {
		t.Errorf("a set whose test fails now: %v", err)
	}
	world.versions[1].State = Superseded
	world.versions[0].Policies += "\n// changed in the store"
	if _, err := world.activate("sales", 1, ToActivate); !errors.Is(err, ErrUnproven) || len(world.order) != 0 {
		t.Errorf("a set that is not the one that was approved: %v", err)
	}
	if len(world.steps) != 0 {
		t.Errorf("steps %+v", world.steps)
	}
}

func TestAdministratorsActivateInTheirArea(t *testing.T) {
	world, foreign := newWorld(t), proposal()
	foreign.Set, foreign.Area = "desk", "support"
	world.versions = []Version{world.stored(proposal(), 1, Approved), world.stored(foreign, 1, Approved)}
	for name, test := range map[string]struct {
		call     callctx.Call
		set      string
		number   int
		expected error
	}{
		"without the right":        {by(bob), "sales", 1, ErrDenied},
		"a set of another area":    {by(dora), "desk", 1, ErrUnknown},
		"a version that is absent": {by(dora), "sales", 2, ErrUnknown},
	} {
		_, err := world.admin.Activate(t.Context(), test.call, test.set, test.number, ToActivate)
		if !errors.Is(err, test.expected) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
