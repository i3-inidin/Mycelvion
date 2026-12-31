// Tests of an instance that compares the store with the evidence chain.

package rollout

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/lifecycle"
)

// An area where the store contradicts the evidence chain halts on every instance in the same way. Neither
// the other areas nor an instance that starts have to wait for the end of that.
func TestAContradictionHaltsItsArea(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		sales, works := approved(t, "sales", 1), approved(t, "works", 1)
		store.enforce(sales)
		store.enforce(works)
		first := store.join(t)
		reason := fmt.Errorf("%w: somebody was here", lifecycle.ErrUnproven)
		store.change(func() { store.disputed = map[wire.Area]error{"sales": reason, "support": reason} })
		pass(patrol)
		second := store.join(t)
		works = approved(t, "works", 2)
		store.enforce(works)
		pass(beat)
		for _, member := range []*member{first, second} {
			member.halts("sales")
			member.halts("support")
			member.has("works", works)
			member.has("desk")
			if _, err := member.Book.InForce("sales"); !errors.Is(err, lifecycle.ErrUnproven) {
				t.Errorf("whoever asks does not learn why: %v", err)
			}
			if member.Book.Current() != nil || !errors.Is(member.Book.Failures(), lifecycle.ErrUnproven) {
				t.Errorf("health: %v, %v", member.Book.Current(), member.Book.Failures())
			}
		}
		if first.Book.Version() != second.Book.Version() {
			t.Errorf("the rules have the names %s and %s", first.Book.Version(), second.Book.Version())
		}
		plan, standings := store.state()
		for name, standing := range standings {
			if standing.Generation != plan.Generation {
				t.Errorf("the others wait for %s", name)
			}
		}

		store.change(func() { store.disputed = nil })
		pass(patrol)
		first.has("sales", sales)
		second.has("sales", sales)
		heard := first.heard()
		if len(heard) != 2 || !strings.Contains(heard[0], "somebody was here") || heard[1] != "" {
			t.Errorf("heard %q", heard)
		}
	})
}

// While K18 is silent nobody knows whether K03 has signed a new version. That is no contradiction, so every
// instance goes on asking, and one that starts waits for the answer.
func TestAnInstanceAsksUntilItKnowsWhoHasSigned(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		first := store.join(t)
		sales := approved(t, "sales", 1)
		store.change(func() { store.disputed = map[wire.Area]error{"sales": errGone} })
		store.enforce(sales)
		pass(beat)
		first.halts("sales")
		first.has("works")
		plan, standings := store.state()
		if standings[first.ID()].Generation == plan.Generation {
			t.Error("the others think that it has the rules in force")
		}
		err := store.enter(t).Start(t.Context())
		if _, standings := store.state(); !errors.Is(err, errGone) || len(standings) != 1 {
			t.Errorf("an instance joins without the answer: %v", err)
		}
		store.change(func() { store.disputed = nil })
		pass(beat)
		first.has("sales", sales)
		store.join(t).has("sales", sales)
	})
}

// While K18 or K13 drops every call, a comparison takes as long as a call may take. Nobody stops deciding
// because of that, also not while a version is being prepared, when an instance has only a few seconds, and not
// when it catches up with the comparison afterwards.
func TestAComparisonThatTakesLongStopsNobody(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		sales := approved(t, "sales", 1)
		store.enforce(sales)
		member := store.join(t)
		store.change(func() { store.slow = brief + rush })
		decides := func(when string, duration time.Duration) {
			for begun := time.Now(); time.Since(begun) < duration; {
				pass(rush / 4)
				if err := member.Book.Current(); err != nil {
					t.Fatalf("%s, after %s: %v", when, time.Since(begun), err)
				}
			}
		}
		compared := func() (count int) {
			store.change(func() { count = store.comparisons })
			return count
		}
		decides("nothing changes", alone+patrol)
		for before := compared(); compared() == before; {
			pass(rush)
		}
		decides("until the next comparison is nearly due", patrol-Life/2)
		before := compared()
		store.know(approved(t, "sales", 2))
		if err := store.Begin(t.Context(), Preparation{ID: "one", Set: "sales", Number: 2}); err != nil {
			t.Fatal(err)
		}
		decides("a version is being prepared", Life-beat)
		if _, standings := store.state(); standings[member.ID()].Prepared != "one" || compared() != before {
			t.Errorf("it says %+v, after %d more comparisons", standings, compared()-before)
		}
		if err := store.End(t.Context(), "one"); err != nil {
			t.Fatal(err)
		}
		decides("the preparation is over", 2*brief)
		if compared() != before+1 {
			t.Errorf("there were %d comparisons afterwards", compared()-before)
		}
		member.has("sales", sales)
	})
}

// Whoever can write to the database can also let a preparation last for ever. The comparison takes place
// nevertheless.
func TestAPreparationWithoutEndKeepsNobodyFromComparing(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		store.enforce(approved(t, "sales", 1))
		member := store.join(t)
		store.know(approved(t, "works", 1))
		if err := store.Begin(t.Context(), Preparation{ID: "one", Set: "works", Number: 1}); err != nil {
			t.Fatal(err)
		}
		pass(beat)
		store.change(func() { store.disputed = map[wire.Area]error{"sales": lifecycle.ErrUnproven} })
		pass(patrol + Life)
		if _, standings := store.state(); standings[member.ID()].Prepared != "one" {
			t.Errorf("it says %+v", standings)
		}
		member.halts("sales")
	})
}

// People put an area right that halts, one set after the other. So an instance loads a version there although
// it could not even read another set.
func TestAnInstanceIsPreparedInAnAreaThatHalts(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		damaged, next := approved(t, "sales", 1), approved(t, "sales", 1)
		damaged.Set, damaged.Policies = "damaged", damaged.Policies+" changed"
		store.enforce(damaged)
		store.know(next)
		store.change(func() { store.disputed = map[wire.Area]error{"sales": lifecycle.ErrUnproven} })
		member := store.join(t)
		member.halts("sales")
		if _, err := member.Prepare(t.Context(), "sales", 1); err != nil {
			t.Errorf("%v, heard %q", err, member.heard())
		}
	})
}

// The rules in the book are from the last comparison. They go on without another one until somebody changes
// the rules: nobody takes over what the evidence chain has not confirmed.
func TestWithoutTheEvidenceChainNobodyTakesOverRules(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		sales := approved(t, "sales", 1)
		store.enforce(sales)
		member := store.join(t)
		store.change(func() { store.silent = errGone })
		pass(patrol + 2*beat)
		member.has("sales", sales)
		if member.Book.Current() != nil || !errors.Is(member.Book.Uncompared(), errGone) {
			t.Errorf("health: %v, %v", member.Book.Current(), member.Book.Uncompared())
		}
		if err := store.enter(t).Start(t.Context()); !errors.Is(err, errGone) {
			t.Errorf("an instance starts: %v", err)
		}
		if _, standings := store.state(); len(standings) != 1 {
			t.Error("the others wait for an instance that has not started")
		}
		next := approved(t, "sales", 2)
		store.enforce(next)
		pass(beat)
		member.halts("sales")
		member.halts("works")

		store.change(func() { store.silent = nil })
		pass(beat)
		member.has("sales", next)
		if heard := member.heard(); member.Book.Uncompared() != nil || len(heard) != 2 || heard[1] != "" {
			t.Errorf("heard %q, health: %v", heard, member.Book.Uncompared())
		}
	})
}
