package rules

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// noon is the time of the signal in the tests.
var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// blocks returns the pattern of a number of blocks within a number of hours.
func blocks(threshold, hours int) Pattern {
	return Pattern{Kind: signals.GuardianBlock, Threshold: threshold, WindowHours: hours}
}

// inForce returns the second version of a rule.
func inForce(id string, state State, pattern Pattern, severity Severity, consequences ...Consequence) InForce {
	return InForce{Version: 2, Setting: Setting{State: state, Rule: Rule{
		ID: id, Pattern: pattern, Severity: severity, Consequences: consequences, HaltScope: signals.Agent,
	}}}
}

// ago returns times before noon.
func ago(hours ...int) []time.Time {
	times := make([]time.Time, len(hours))
	for index, each := range hours {
		times[index] = noon.Add(-time.Duration(each) * time.Hour)
	}
	return times
}

func TestTheHighestSeverityCountsAndEveryConsequenceIsTakenOnce(t *testing.T) {
	outcome := Apply([]InForce{
		inForce("first", Active, blocks(1, 24), Medium, Notify),
		inForce("second", Active, blocks(1, 24), High, Halt, Notify),
		inForce("third", Active, blocks(1, 24), Low, Halt),
		inForce("watching", Shadow, blocks(1, 24), Critical, Revalidate),
	}, noon, nil)
	reactions := []Reaction{{Notify, "", "first@2"}, {Halt, signals.Agent, "second@2"}}
	if outcome.Severity != High || !slices.Equal(outcome.Reactions, reactions) ||
		!slices.Equal(outcome.Applied, []string{"first@2", "second@2", "third@2"}) ||
		!slices.Equal(outcome.Watching, []string{"watching@2"}) {
		t.Errorf("outcome %+v", outcome)
	}
}

func TestARuleWaitsForEnoughSignalsInItsTime(t *testing.T) {
	repeated := []InForce{inForce("repeated", Active, blocks(3, 24), High, Notify)}
	for name, one := range map[string]struct {
		earlier []time.Time
		applies bool
	}{
		"the first signal":               {nil, false},
		"the second one":                 {ago(1), false},
		"the third one":                  {ago(1, 2), true},
		"the third one at the last hour": {ago(1, 24), true},
		"the third one too late":         {ago(1, 25), false},
		"many":                           {ago(0, 0, 1, 1, 30), true},
	} {
		if applies := len(Apply(repeated, noon, one.earlier).Applied) == 1; applies != one.applies {
			t.Errorf("%s: applies %v", name, applies)
		}
	}
}

func TestASignalThatNoRuleCoversIsLowAndHasNoConsequence(t *testing.T) {
	outcome := Apply([]InForce{inForce("watching", Shadow, blocks(1, 24), Critical, Halt)}, noon, nil)
	if outcome.Severity != Low || len(outcome.Reactions) != 0 {
		t.Errorf("outcome %+v", outcome)
	}
}

func TestReachIsWhatTheRulesHaveToKnow(t *testing.T) {
	if count, window := Reach([]InForce{inForce("one", Active, blocks(1, 700), Low)}); count != 0 || window != 0 {
		t.Errorf("a rule for one signal needs no other: %d in %v", count, window)
	}
	count, window := Reach([]InForce{
		inForce("few", Active, blocks(2, 48), Low), inForce("many", Shadow, blocks(10, 1), Low),
		inForce("one", Active, blocks(1, 700), Low),
	})
	if count != 9 || window != 48*time.Hour {
		t.Errorf("reach %d in %v", count, window)
	}
}
