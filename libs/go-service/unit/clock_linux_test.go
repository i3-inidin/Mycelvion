package unit

import (
	"testing"
	"time"
)

func TestTheKernelKnowsTheErrorOfTheClock(t *testing.T) {
	largest, known := clockError()
	if !known || largest <= 0 || largest > 16*time.Second {
		t.Errorf("the clock can be wrong by %s (known: %t)", largest, known)
	}
}
