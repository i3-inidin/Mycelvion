// What an area demands of its agents (K02 LLD part 5, 4).

package agents

import (
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

const (
	day = 24 * time.Hour
	// longest is the longest running time that an agent can have (K02 LLD part 5, 4).
	longest = wire.Duration(day)
)

// Rules are what an area demands of its agents.
type Rules struct {
	// Ceiling is how far its agents go by themselves at most.
	Ceiling Autonomy
	// Grace is how long an agent works on when one of those who answer for it has changed.
	Grace time.Duration
	// Review is the longest time between two reviews of the same kind.
	Review time.Duration
}

// Standard returns the rules of an installation that decides nothing about agents.
func Standard() Rules {
	return Rules{Ceiling: Unattended, Grace: 7 * day, Review: 180 * day}
}

// AreaRules are the rules by area. Those of the empty area hold wherever an area has none of its own.
type AreaRules map[wire.Area]Rules

// Of returns the rules of an area.
func (r AreaRules) Of(area wire.Area) Rules {
	for _, name := range []wire.Area{area, ""} {
		if rules, found := r[name]; found {
			return rules
		}
	}
	return Standard()
}
