// Tests of the comparison: what people and K03 have written into the evidence chain, against what the
// store shows.

package provenance

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

var errSilent = errors.New("does not answer")

func TestEverySwitchEndsWithOneEntry(t *testing.T) {
	world := newWorld(t)
	first, second := world.approved("sales", "sales", 1), world.approved("sales", "sales", 2)
	for _, step := range []struct {
		version lifecycle.Version
		change  lifecycle.Change
	}{{first, lifecycle.ToActivate}, {second, lifecycle.ToActivate}, {first, lifecycle.ToRollBack}} {
		world.enforce(step.version, step.change)
		begun, before := world.last(), len(world.chain)
		world.agrees("after a switch")
		world.agrees("a minute later")
		said := world.last()
		expected := Proof{
			Leaf: said.Leaf, Epoch: 1, Set: "sales", Version: step.version.Number, Change: InForce,
			Hash: step.version.Hash, Switch: begun.Leaf,
		}
		if said != expected || len(world.chain) != before+1 {
			t.Errorf("after the %s of version %d there are %d more entries, the last one is %+v",
				step.change, step.version.Number, len(world.chain)-before, said)
		}
	}
}

// The entry about a switch is older than the change itself. When that fails, the rules stay as they are, and
// the version does not come into force later without another entry.
func TestAFailedSwitchHasNoEffect(t *testing.T) {
	world := newWorld(t)
	first, second := world.approved("sales", "sales", 1), world.approved("sales", "sales", 2)
	world.step(dora, first, lifecycle.ToActivate)
	world.agrees("the first switch has failed")
	world.enforce(first, lifecycle.ToActivate)
	world.agrees("after a switch")
	world.step(dora, second, lifecycle.ToActivate)
	world.agrees("the next switch has failed")
	if said := world.last(); said.Change != InForce || said.Version != 1 {
		t.Errorf("after the failed switch the chain says %+v", said)
	}
	world.put(second)
	if why := world.disputes()["sales"]; !errors.Is(why, lifecycle.ErrUnproven) {
		t.Errorf("the version comes into force without an entry: %v", why)
	}
}

func TestAStoreThatSaysSomethingElseIsDisputed(t *testing.T) {
	third := rules(t, "sales", "sales", 3)
	for name, test := range map[string]struct {
		change func(world *world)
		// expected is a part of the reason in every area that is disputed.
		expected map[wire.Area]string
	}{
		"an older version is back": {func(world *world) {
			world.put(rules(t, "sales", "sales", 1))
		}, map[wire.Area]string{"sales": "version 2 of sales is in force, not version 1"}},
		"the set is gone": {func(world *world) {
			world.stored = slices.DeleteFunc(world.stored, func(each lifecycle.Version) bool {
				return each.Set == "sales"
			})
		}, map[wire.Area]string{"sales": "version 2 of sales is in force, but the area does not have it"}},
		"other rules": {func(world *world) {
			changed := rules(t, "sales", "sales", 2)
			changed.Policies += " changed"
			world.put(changed)
		}, map[wire.Area]string{"sales": "are not those that were proposed"}},
		"other rules with their own hash": {func(world *world) {
			changed := rules(t, "sales", "sales", 5)
			changed.Number = 2
			world.put(changed)
		}, map[wire.Area]string{"sales": "version 2 of sales was proposed with other rules"}},
		"another area": {func(world *world) {
			world.put(rules(t, "sales", "support", 2))
		}, map[wire.Area]string{"support": "sales is a set of the area sales", "sales": "the area does not have it"}},
		"nobody has proposed it": {func(world *world) { world.put(third) },
			map[wire.Area]string{"sales": "nobody has proposed version 3 of sales"}},
		"nobody has approved it": {func(world *world) {
			world.step(dora, third, lifecycle.ToPropose)
			world.put(third)
		}, map[wire.Area]string{"sales": "no second person has approved version 3"}},
		"its proposer has approved it": {func(world *world) {
			world.step(dora, third, lifecycle.ToPropose)
			world.step(dora, third, lifecycle.ToApprove)
			world.put(third)
		}, map[wire.Area]string{"sales": "no second person has approved version 3"}},
		"rejected after its approval": {func(world *world) {
			world.approved("sales", "sales", 3)
			world.step(gina, third, lifecycle.ToReject)
			world.put(third)
		}, map[wire.Area]string{"sales": "it was rejected since"}},
		"approved only": {func(world *world) { world.put(world.approved("sales", "sales", 3)) },
			map[wire.Area]string{"sales": "version 2 of sales is in force, not version 3"}},
		"a new set, approved only": {func(world *world) { world.put(world.approved("extra", "sales", 1)) },
			map[wire.Area]string{"sales": "nobody has put version 1 of extra into force"}},
	} {
		world := newWorld(t)
		world.enforce(world.approved("sales", "sales", 1), lifecycle.ToActivate)
		world.enforce(world.approved("desk", "support", 1), lifecycle.ToActivate)
		world.enforce(world.approved("sales", "sales", 2), lifecycle.ToActivate)
		world.agrees("before the change")
		test.change(world)
		found := world.disputes()
		for area, reason := range test.expected {
			if why := found[area]; !errors.Is(why, lifecycle.ErrUnproven) || !strings.Contains(why.Error(), reason) {
				t.Errorf("%s: in the area %s: %v", name, area, why)
			}
		}
		if len(found) != len(test.expected) {
			t.Errorf("%s: disputed are %v", name, found)
		}
	}
}

// Whoever puts an area right has to learn which sets are wrong, and what the chain has instead.
func TestAnAreaLearnsWhichOfItsSetsAreWrong(t *testing.T) {
	world := newWorld(t)
	first, second := world.approved("sales", "sales", 1), world.approved("sales", "sales", 2)
	good, lost := world.approved("good", "sales", 1), world.approved("lost", "sales", 1)
	for _, version := range []lifecycle.Version{first, good, lost, second, world.approved("desk", "support", 1)} {
		world.enforce(version, lifecycle.ToActivate)
	}
	world.enforce(world.approved("moved", "support", 1), lifecycle.ToActivate)
	world.agrees("before the change")
	world.stored = []lifecycle.Version{
		good, first, rules(t, "extra", "sales", 7), rules(t, "moved", "sales", 1),
	}
	versions, disputed, err := world.history.Proven(t.Context(), "sales", world.inArea)
	if err != nil || len(versions) != 1 || versions[0].Set != "good" {
		t.Errorf("proven are %+v, %v", versions, err)
	}
	for set, expected := range map[string]lifecycle.Dispute{
		"sales": {Stored: 1, Proven: 2, Hash: second.Hash},
		"lost":  {Proven: 1, Hash: lost.Hash},
		"extra": {Stored: 7},
		// The version that the other area has is not said here.
		"moved": {Stored: 1},
	} {
		found := disputed[set]
		if !errors.Is(found.Why, lifecycle.ErrUnproven) {
			t.Errorf("nobody learns why %s is wrong", set)
		}
		found.Why = nil
		if found != expected {
			t.Errorf("%s: %+v", set, found)
		}
	}
	if len(disputed) != 4 {
		t.Errorf("disputed are %v", disputed)
	}
}

// A listing takes no lock. When a switch ends meanwhile, it must not call the version before it wrong.
func TestTheEndOfASwitchIsNoContradictionEither(t *testing.T) {
	world := newWorld(t)
	first, second := world.approved("sales", "sales", 1), world.approved("sales", "sales", 2)
	world.enforce(first, lifecycle.ToActivate)
	world.agrees("after the first switch")
	world.step(dora, second, lifecycle.ToActivate)
	world.during = func() {
		world.put(second)
		if err := world.End(t.Context(), world.last(), second); err != nil {
			t.Error(err)
		}
	}
	versions, disputed, err := world.history.Proven(t.Context(), "sales", world.inArea)
	if err != nil || len(disputed) != 0 || len(versions) != 1 || versions[0].Number != 2 {
		t.Errorf("%+v, disputed %v, %v", versions, disputed, err)
	}
}

// While somebody asks the store, others change the rules. The store is asked again then, and only then.
func TestASwitchDuringTheComparisonIsNoContradiction(t *testing.T) {
	world := newWorld(t)
	first, second := world.approved("sales", "sales", 1), world.approved("sales", "sales", 2)
	world.enforce(first, lifecycle.ToActivate)
	for name, test := range map[string]struct {
		during func()
		asked  int
	}{
		"a switch":   {func() { world.enforce(second, lifecycle.ToActivate) }, 2},
		"a proposal": {func() { world.approved("sales", "sales", 3) }, 1},
	} {
		world.during, world.asked = test.during, 0
		world.agrees(name)
		if world.asked != test.asked {
			t.Errorf("%s: the store was asked %d times", name, world.asked)
		}
	}
}

// Every instance says how a switch has ended, and one of them can be late.
func TestALateWordChangesNothing(t *testing.T) {
	world := newWorld(t)
	first, second := world.approved("sales", "sales", 1), world.approved("sales", "sales", 2)
	world.enforce(first, lifecycle.ToActivate)
	begun := world.last()
	world.enforce(second, lifecycle.ToActivate)
	world.agrees("after two switches")
	if err := world.End(t.Context(), begun, first); err != nil {
		t.Fatal(err)
	}
	world.agrees("after the word about the first one")
}

func TestTheChainKnowsWhoStandsBehindAVersion(t *testing.T) {
	world := newWorld(t)
	approved, proposed := world.approved("sales", "sales", 4), rules(t, "sales", "sales", 5)
	world.step(gina, proposed, lifecycle.ToPropose)
	if err := world.history.Approved(t.Context(), approved); err != nil {
		t.Error(err)
	}
	for _, version := range []lifecycle.Version{proposed, rules(t, "desk", "sales", 1)} {
		if err := world.history.Approved(t.Context(), version); !errors.Is(err, lifecycle.ErrUnproven) {
			t.Errorf("version %d of %s: %v", version.Number, version.Set, err)
		}
	}
	for set, expected := range map[string]struct {
		area wire.Area
		last int
	}{"sales": {"sales", 5}, "desk": {"", 0}} {
		area, last, err := world.history.Last(t.Context(), set)
		if err != nil || area != expected.area || last != expected.last {
			t.Errorf("the last version of %s is %d in the area %q, %v", set, last, area, err)
		}
	}
}

func TestWithoutItsSourcesNothingIsCertain(t *testing.T) {
	for name, set := range map[string]func(world *world){
		"chain": func(world *world) { world.noChain = errSilent },
		"store": func(world *world) { world.noStore = errSilent },
		"entry": func(world *world) { world.noEnd = errSilent },
	} {
		world := newWorld(t)
		world.enforce(world.approved("sales", "sales", 1), lifecycle.ToActivate)
		set(world)
		_, _, err := world.history.Proven(t.Context(), "sales", world.inArea)
		if isSilent := errors.Is(err, errSilent); isSilent != (name != "entry") {
			t.Errorf("%s: %v", name, err)
		}
		if found, err := world.history.Compare(t.Context(), world.inForce); !errors.Is(err, errSilent) {
			t.Errorf("%s: %v, %v", name, found, err)
		}
		world.noChain, world.noStore, world.noEnd = nil, nil, nil
		world.agrees(name)
		if world.last().Change != InForce {
			t.Errorf("%s: nobody says how the switch has ended", name)
		}
	}
	world := newWorld(t)
	version := world.approved("sales", "sales", 1)
	world.step(dora, version, "renamed")
	for range 2 {
		if err := world.history.Approved(t.Context(), version); err == nil {
			t.Error("an entry that nobody understands does not matter")
		}
	}
}
