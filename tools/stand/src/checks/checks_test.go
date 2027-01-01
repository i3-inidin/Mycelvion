// What a call does while something halts or is missing.

package checks

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestOnlyWhatHaltsOrIsMissingIsAskedAgain(t *testing.T) {
	halt, missing := failed(t, "k14", "halted.provider"), failed(t, "k13", "unavailable.provider")
	denial := failed(t, "k14", "forbidden.denied")
	for name, test := range map[string]struct {
		wait     time.Duration
		answers  []error
		expected error
		calls    int
	}{
		"it goes well at once":      {time.Minute, []error{nil}, nil, 1},
		"it goes well after a halt": {time.Minute, []error{halt, missing, nil}, nil, 3},
		"a refusal ends it":         {time.Minute, []error{halt, denial, nil}, denial, 2},
		"it halts for too long":     {1500 * time.Millisecond, []error{halt, halt, halt, nil}, halt, 3},
		"a refusal ends it at once": {time.Minute, []error{denial, nil}, denial, 1},
	} {
		synctest.Test(t, func(t *testing.T) {
			calls := 0
			err := patiently(context.Background(), test.wait, func() error {
				calls++
				return test.answers[calls-1]
			})
			if !errors.Is(err, test.expected) || (test.expected == nil) != (err == nil) || calls != test.calls {
				t.Errorf("%s: %v after %d calls", name, err, calls)
			}
		})
	}
}
