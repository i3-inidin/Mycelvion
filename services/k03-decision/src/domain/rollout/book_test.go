// Tests of the rules in force while the operator switches features on and off.

package rollout

import (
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
		name := member.book.Version()
		for area, other := range map[wire.Area]wire.Area{"sales": "works", "works": "sales"} {
			before, err := member.book.InForce(area)
			if err != nil {
				t.Fatal(err)
			}
			store.change(func() { store.on = map[wire.Area][]string{other: {absences}} })
			if elsewhere, err := member.book.InForce(area); err != nil || elsewhere != before {
				t.Errorf("a feature of the area %s changes the rules in the area %s: %v", other, area, err)
			}
			store.change(func() { store.on = map[wire.Area][]string{area: {absences}} })
			if after, err := member.book.InForce(area); err != nil || after.Version == before.Version {
				t.Errorf("a feature changes nothing in the area %s: %v", area, err)
			}
			store.change(func() { store.on = nil })
		}
		member.has("sales")
		member.has("works", works)
		if member.book.Version() != name {
			t.Errorf("the sets have the names %s and %s", name, member.book.Version())
		}
	})
}
