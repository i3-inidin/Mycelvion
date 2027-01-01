// Tests of the codes with which the evidence chain and the log name a cause.

package failures_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/adapters/failures"
	"github.com/i3-inidin/Mycelvion/services/k05-assistant/src/domain/answers"
)

func TestEveryCauseHasACode(t *testing.T) {
	own := servicetest.Catalogue(t, "k05")
	from := func(meaning, reason string) error {
		received := servicetest.Catalogue(t, "k10").New(reason)
		return failures.Of(answers.Model, own.New(meaning, problem.Via("k10", "generate", received)))
	}
	for want, causes := range map[string][]error{
		"k10.unavailable.overloaded": {from("unavailable.provider", "unavailable.overloaded")},
		// It was too slow for the time it always gets, and the answer had time left.
		"k10.unavailable.deadline": {from("unavailable.provider", "unavailable.deadline")},
		// Whoever notices it first, it is the time of the answer that is over.
		"k05.unavailable.deadline": {
			from("unavailable.deadline", "unavailable.deadline"), context.DeadlineExceeded,
			fmt.Errorf("the caller left: %w", context.Canceled),
		},
		"k05.internal.bad_response": {&answers.Failure{Part: answers.Model, Cause: errors.New("no JSON")}},
		"k05.internal.unexpected":   {errors.New("a defect")},
	} {
		for _, cause := range causes {
			if got := failures.Code(own, cause); got != want {
				t.Errorf("%q has the code %s, not %s", cause, got, want)
			}
		}
	}
}

func TestWhatPassesIsNotAboutOneThing(t *testing.T) {
	own := servicetest.Catalogue(t, "k05")
	for want, causes := range map[bool][]error{
		true: {
			own.New("halted.provider"), fmt.Errorf("answer: %w", own.New("unavailable.provider")),
			fmt.Errorf("the unit ends: %w", context.Canceled), context.DeadlineExceeded,
		},
		false: {own.New("internal.unexpected"), own.New("forbidden.denied"), errors.New("sealed for another place")},
	} {
		for _, cause := range causes {
			if failures.Passing(cause) != want {
				t.Errorf("%q passes: %t", cause, !want)
			}
		}
	}
}
