// Tests of what counts as an erasure that a holder has carried out again (K17 LLD 3.6).

package requests

import (
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

func TestWhatIsARepetition(t *testing.T) {
	again := Confirmation{Result: Done, Round: 1, Repeated: wire.At(noon.Add(day))}
	for name, each := range map[string]struct {
		kind   Kind
		before Result
		said   Confirmation
		wanted bool
	}{
		"after done":           {Erasure, Done, again, true},
		"after nothing held":   {Erasure, NothingHeld, again, true},
		"after a part":         {Erasure, Partial, again, true},
		"after a legal hold":   {Erasure, RefusedHold, again, false},
		"without a time":       {Erasure, Done, Confirmation{Result: Done, Round: 1}, false},
		"of an access request": {Access, NothingHeld, again, false},
		"without a first time": {Erasure, "", again, false},
	} {
		t.Run(name, func(t *testing.T) {
			request := opened(each.kind)
			request.Ask(noon)
			if each.before != "" {
				request.says(t, "k02", each.before, noon)
			}
			if found := request.Repeats("k02", each.said); found != each.wanted {
				t.Errorf("a repetition: %t instead of %t", found, each.wanted)
			}
		})
	}
	if opened(Erasure).Repeats("k07", again) {
		t.Error("a component that K17 has not asked repeats an erasure")
	}
}

// The same repetition counts once, and the next restore is another one.
func TestARepetitionCountsOnce(t *testing.T) {
	request := opened(Erasure)
	request.Ask(noon)
	request.says(t, "k02", Done, noon)
	part := request.Part("k02")
	for _, each := range []struct {
		at     time.Time
		wanted bool
	}{{noon.Add(day), true}, {noon.Add(day), false}, {noon.Add(2 * day), true}} {
		if found := part.Repeat(Confirmation{Result: Done, Repeated: wire.At(each.at)}); found != each.wanted {
			t.Errorf("the repetition of %s counts: %t", each.at, found)
		}
	}
	if part.State != PartState(Done) || !part.Confirmed.Equal(noon) {
		t.Errorf("a repetition changes the part: %+v", part)
	}
}
