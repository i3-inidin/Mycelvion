// Tests of the rules in force: while the operator switches features on and off, and what has no effect in them.

package rollout

import (
	"strings"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// A feature counts from the next question on, in its area only. The instances learn of it one after the
// other, so it does not change the name under which they compare what they have loaded.
func TestAFeatureChangesTheRulesOfItsArea(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		works := approved(t, "works", 1)
		store.enforce(works)
		member := store.join(t)
		name := member.Book.Version()
		for area, other := range map[wire.Area]wire.Area{"sales": "works", "works": "sales"} {
			before, err := member.Book.InForce(area)
			if err != nil {
				t.Fatal(err)
			}
			store.change(func() { store.on = map[wire.Area][]string{other: {absences}} })
			if elsewhere, err := member.Book.InForce(area); err != nil || elsewhere != before {
				t.Errorf("a feature of the area %s changes the rules in the area %s: %v", other, area, err)
			}
			store.change(func() { store.on = map[wire.Area][]string{area: {absences}} })
			if after, err := member.Book.InForce(area); err != nil || after.Version == before.Version {
				t.Errorf("a feature changes nothing in the area %s: %v", area, err)
			}
			store.change(func() { store.on = nil })
		}
		member.has("sales")
		member.has("works", works)
		if member.Book.Version() != name {
			t.Errorf("the sets have the names %s and %s", name, member.Book.Version())
		}
	})
}

// A version from before the release that decides about halts alone stays in force, but somebody has to learn that
// a part of it does not count any more.
func TestTheBookNamesRulesWithoutEffect(t *testing.T) {
	inTime(t, func(t *testing.T, store *meeting) {
		old := approved(t, "sales", 1)
		old.Disabled = []string{"default.halt.operators"}
		old.Policies += "\n" + `@id("sales.stop") @reason("test")
forbid (principal, action == Mycelvion::Action::"halt.release", resource);`
		store.enforce(hashed(t, old))
		store.enforce(approved(t, "works", 1))
		member := store.join(t)
		if _, err := member.Book.InForce("sales"); err != nil {
			t.Errorf("the other rules of the set do not count: %v", err)
		}
		idle := member.Book.Overruled()
		if idle == nil {
			t.Fatal("nobody learns of it")
		}
		for _, part := range []string{
			"area sales: version 1 of sales: ", "default.halt.operators cannot be disabled",
			"sales.stop is about halt.release",
		} {
			if !strings.Contains(idle.Error(), part) {
				t.Errorf("%q does not say %q", idle, part)
			}
		}
		if strings.Contains(idle.Error(), "works") {
			t.Errorf("%q names a set without such rules", idle)
		}
		store.enforce(approved(t, "sales", 2))
		pass(beat)
		if idle := member.Book.Overruled(); idle != nil {
			t.Errorf("after the next version: %v", idle)
		}
	})
}
