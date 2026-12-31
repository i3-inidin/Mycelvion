// Tests of what the answers of K02 mean. The questions are part of the tests of the unit.

package identity

import (
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestOnlyAClearAnswerSaysHowItStands(t *testing.T) {
	const anna, ben wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41", "p-01h2xcejqtf2nbrexx3vqjhp42"
	before := time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)
	long := wire.At(before.AddDate(0, 0, -1))
	for name, each := range map[string]struct {
		facts    facts
		standing Standing
	}{
		"who has left":            {facts{anna, "person", "deprovisioned", long}, Gone},
		"who is erased":           {facts{anna, "person", "erased", long}, Gone},
		"who left again just now": {facts{anna, "person", "deprovisioned", wire.At(before)}, Recent},
		"who left at no time":     {facts{Principal: anna, Kind: "person", State: "deprovisioned"}, ""},
		"who is there":            {facts{anna, "person", "active", long}, Present},
		"who is suspended":        {facts{anna, "person", "suspended", long}, Present},
		"a state of agents":       {facts{anna, "person", "retired", long}, ""},
		"somebody else":           {facts{ben, "person", "deprovisioned", long}, ""},
		"who is no person":        {facts{anna, "agent", "deprovisioned", long}, ""},
		"an empty answer":         {facts{}, ""},
	} {
		standing, err := each.facts.standing(anna, before)
		if standing != each.standing || (each.standing == "") != errors.Is(err, ErrUnclear) {
			t.Errorf("%s: %q, %v", name, standing, err)
		}
	}
}
