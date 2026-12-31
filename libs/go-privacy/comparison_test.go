// Tests of when a unit asks K17 what its database lacks.

package privacy

import (
	"errors"
	"testing"
	"time"
)

// A running unit asks regularly, because the time in a database that was put back to a moment ago can be the one
// that the unit knows. While K17 does not answer, the unit goes on and the question stays due.
func TestARunningUnitAsksRegularly(t *testing.T) {
	begin := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	at := func(after time.Duration) mark { return mark{until: begin.Add(after), plausible: true} }
	var known comparison
	if !known.due(at(0)) {
		t.Error("a unit that has just started does not ask")
	}
	if !known.reached(begin, true) {
		t.Error("the first comparison does not count as the first")
	}
	for passed := watch; passed < often; passed += watch {
		if known.due(at(passed)) {
			t.Fatalf("the unit asks again after %s", passed)
		}
		if known.reached(begin.Add(passed), false) {
			t.Fatal("a look without a question counts as the first comparison")
		}
	}
	if !known.due(at(often)) {
		t.Errorf("the unit does not ask after %s", often)
	}
	known.failures = 3
	if !known.due(at(often)) || known.pause(nil) != watch {
		t.Error("without an answer the unit does not ask again at its next look")
	}
	known.reached(begin.Add(often), true)
	if known.due(at(often+watch)) || known.failures != 0 {
		t.Error("after an answer the unit goes on asking")
	}
	known.restart()
	if !known.due(at(often+watch)) || !errors.Is(known.missing(), errNotCompared) {
		t.Error("after the database was put back the unit does not ask at once")
	}
}
