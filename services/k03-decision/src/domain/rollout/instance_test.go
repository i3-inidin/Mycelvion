// Tests of an instance in simulated time: it follows the others, and it stops when it cannot be sure
// of the rules in force.

package rollout

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

var errGone = errors.New("the store does not answer")

func TestInstancesFollowTheRulesInForce(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		works := approved(t, "works", 1)
		store.enforce(works)
		first, second := store.join(t), store.join(t)
		first.has("sales")
		first.has("works", works)
		before, err := first.Book.InForce("works")
		if err != nil {
			t.Fatal(err)
		}
		name := first.Book.Version()
		for number := range 2 {
			next := approved(t, "sales", number+1)
			store.enforce(next)
			pass(beat)
			plan, standings := store.state()
			for _, member := range []*member{first, second} {
				member.has("sales", next)
				member.has("works", works)
				if said := standings[member.ID()].Generation; said != plan.Generation {
					t.Errorf("the others hear of generation %d, not of %d", said, plan.Generation)
				}
			}
			if first.Book.Version() != second.Book.Version() || first.Book.Version() == name {
				t.Errorf("the rules have the names %s and %s", first.Book.Version(), second.Book.Version())
			}
			name = first.Book.Version()
		}
		if after, err := first.Book.InForce("works"); err != nil || after != before {
			t.Errorf("the rules of an unchanged area were read again: %v", err)
		}
	})
}

func TestNobodyDecidesBeforeTheRulesAreKnown(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		store.enter(t).halts("sales")
	})
}

func TestAnInstanceStopsBeforeTheOthersForgetIt(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		member := store.join(t)
		met := time.Now()
		store.fail(errGone)
		time.Sleep(alone - time.Millisecond)
		member.has("sales")
		time.Sleep(time.Millisecond)
		member.halts("sales")
		if silent := time.Since(met); silent >= Silence || member.Book.Current() == nil {
			t.Errorf("it stops after %s", silent)
		}
		store.fail(nil)
		pass(beat)
		member.has("sales")
		if heard := member.heard(); !slices.Equal(heard, []string{errGone.Error(), ""}) {
			t.Errorf("heard %q", heard)
		}
	})
}

// Once an instance has said that it is prepared, nobody waits for it any more.
func TestAPreparedInstanceStopsSoonerAlone(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		member := store.join(t)
		store.know(approved(t, "sales", 1))
		if err := store.Begin(t.Context(), Preparation{ID: "one", Set: "sales", Number: 1}); err != nil {
			t.Fatal(err)
		}
		pass(beat)
		if _, standings := store.state(); standings[member.ID()].Prepared != "one" {
			t.Fatalf("it says %+v", standings)
		}
		member.has("sales")
		store.fail(errGone)
		pass(brief - rush)
		member.has("sales")
		pass(rush)
		member.halts("sales")

		store.fail(nil)
		if err := store.End(t.Context(), "one"); err != nil {
			t.Fatal(err)
		}
		pass(beat)
		store.fail(errGone)
		pass(2 * brief)
		member.has("sales")
	})
}

func TestAPreparationWaitsForEveryInstance(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		first, second := store.join(t), store.join(t)
		store.know(approved(t, "sales", 1))
		preparation, err := first.Prepare(t.Context(), "sales", 1)
		if err != nil {
			t.Fatal(err)
		}
		if _, standings := store.state(); standings[second.ID()].Prepared != preparation {
			t.Errorf("the other instance says %+v", standings)
		}
		if err := first.Confirm(t.Context(), preparation); err != nil {
			t.Error(err)
		}
		err = first.Release(t.Context(), preparation)
		if plan, _ := store.state(); err != nil || plan.Preparation.ID != "" {
			t.Errorf("after the release: %+v, %v", plan, err)
		}

		store.change(func() { store.standings["lost"] = Standing{Instance: "lost"} })
		asked := time.Now()
		_, err = first.Prepare(t.Context(), "sales", 1)
		if !errors.Is(err, lifecycle.ErrInstances) || !strings.Contains(err.Error(), "lost") {
			t.Errorf("with an instance that does not answer: %v", err)
		}
		if plan, _ := store.state(); time.Since(asked) != patience || plan.Preparation.ID != "" {
			t.Errorf("after %s: %+v", time.Since(asked), plan)
		}
	})
}

// Whoever has changed the rules can rely on them as soon as the answer is there, whichever instance
// decides next.
func TestASwitchIsOverWhenNobodyDecidesByTheOldRules(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		first, second := store.join(t), store.join(t)
		settles := func(number int, before func()) time.Duration {
			t.Helper()
			next := approved(t, "sales", number)
			store.know(next)
			if _, err := first.Prepare(t.Context(), "sales", number); err != nil {
				t.Fatal(err)
			}
			before()
			store.enforce(next)
			switched := time.Now()
			first.Settle(t.Context())
			return time.Since(switched)
		}
		if took := settles(1, func() {}); took > 2*rush {
			t.Errorf("two instances need %s", took)
		}
		first.has("sales", approved(t, "sales", 1))
		second.has("sales", approved(t, "sales", 1))

		vanish := func() {
			second.stop()
			pass(0)
		}
		if took := settles(2, vanish); took != brief {
			t.Errorf("without a word from the other one it takes %s", took)
		}
		first.has("sales", approved(t, "sales", 2))
		second.halts("sales")
	})
}

func TestAnInstanceDoesNotConfirmWhatItCannotRead(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		member := store.join(t)
		changed := approved(t, "sales", 1)
		changed.Policies += " "
		store.know(changed)
		for number, reason := range map[int]string{1: "are not those that were proposed", 2: "is not in the store"} {
			if _, err := member.Prepare(t.Context(), "sales", number); !errors.Is(err, lifecycle.ErrInstances) {
				t.Errorf("version %d: %v", number, err)
			}
			if heard := strings.Join(member.heard(), "\n"); !strings.Contains(heard, reason) {
				t.Errorf("version %d: nobody hears why: %q", number, heard)
			}
		}
		member.has("sales")
	})
}

// Such rules are proven, so an instance of the release before can still decide by them. One that cannot read them
// does not take its place.
func TestRulesThatNobodyCanReadHaltOnlyTheirArea(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		member := store.join(t)
		newer := approved(t, "sales", 1)
		newer.Policies += " unless { true };"
		store.enforce(hashed(t, newer))
		pass(beat)
		member.halts("sales")
		member.has("works")
		if member.Book.Failures() == nil || member.Book.Current() != nil {
			t.Errorf("health: %v, %v", member.Book.Failures(), member.Book.Current())
		}
		if plan, standings := store.state(); standings[member.ID()].Generation == plan.Generation {
			t.Error("the others think that it has the rules in force")
		}
		err := store.enter(t).Start(t.Context())
		if _, standings := store.state(); err == nil || len(standings) != 1 {
			t.Error("an instance joins without the rules of all areas")
		}
		next := approved(t, "sales", 2)
		store.enforce(next)
		pass(beat)
		member.has("sales", next)
		if err := member.Book.Failures(); err != nil {
			t.Error(err)
		}
	})
}

// The rules of any area may have changed, so an instance that cannot read them stops at once.
func TestAnInstanceThatIsBehindDecidesNothing(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		member := store.join(t)
		next := approved(t, "sales", 1)
		store.change(func() { store.unread = errGone })
		store.enforce(next)
		pass(beat)
		member.halts("sales")
		member.halts("works")
		store.change(func() { store.unread = nil })
		pass(beat)
		member.has("sales", next)
		member.has("works")
	})
}

func TestTheOthersDoNotWaitForAnInstanceThatHasLeft(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		member := store.join(t)
		left := make(chan error, 1)
		go func() { left <- member.Leave(t.Context()) }()
		pass(0)
		if _, standings := store.state(); len(standings) != 1 {
			t.Error("it leaves while it still follows the others")
		}
		member.stop()
		err := <-left
		if _, standings := store.state(); err != nil || len(standings) != 0 {
			t.Errorf("after it has left: %+v, %v", standings, err)
		}
		// What it has already received is still decided.
		member.has("sales")
		pass(brief)
		member.halts("sales")
	})
}
