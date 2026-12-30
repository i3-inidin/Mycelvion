// How the rules in force become those that an installation wants.

package rules

import (
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// Retired is the state of a version that no longer counts and no longer watches.
const Retired State = "retired"

// Revise returns what has to change so that the wanted rules are in force: versions that begin, and
// versions that retire. Latest has the last version of every rule there ever was, so that a number is
// used only once. A proposal stays until a wanted rule has its ID.
func Revise(latest []InForce, wanted []Setting, now time.Time) []InForce {
	others := make(map[string]InForce, len(latest))
	for _, each := range latest {
		others[each.Rule.ID] = each
	}
	var changes []InForce
	for _, each := range wanted {
		before := others[each.Rule.ID]
		delete(others, each.Rule.ID)
		if !before.equal(each) {
			changes = append(changes, InForce{Setting: each, Version: before.Version + 1, Since: wire.At(now)})
		}
	}
	for _, each := range latest {
		_, unwanted := others[each.Rule.ID]
		if unwanted && each.State != Retired && each.Origin != Proposal {
			each.State, each.Since = Retired, wire.At(now)
			changes = append(changes, each)
		}
	}
	return changes
}

// equal reports whether two settings say the same.
func (s Setting) equal(other Setting) bool {
	one, two := s.Rule, other.Rule
	return s.State == other.State && s.Origin == other.Origin && one.ID == two.ID &&
		one.Pattern == two.Pattern && one.Severity == two.Severity && one.HaltScope == two.HaltScope &&
		slices.Equal(one.Consequences, two.Consequences)
}
