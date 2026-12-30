package limits_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/limits"
)

// declared is what the manifest of an agent allows at most.
var declared = limits.Limits{
	ActionTypes: []string{"mail.send", "file.write"}, Tools: []string{}, Models: []string{"large-3", "small-2"},
	DataClasses: []string{"public", "internal"}, Autonomy: limits.Supervised, MaxRuntime: "PT2H", MaxSteps: 40,
	RuleOfTwo: []string{"sensitive_data"},
}

func TestWhatNobodyNamesStays(t *testing.T) {
	made, err := declared.Narrow(limits.Limits{}, true)
	if err != nil || !reflect.DeepEqual(made, declared) {
		t.Errorf("%+v, %v", made, err)
	}
}

func TestLimitsCanBeNarrower(t *testing.T) {
	made, err := declared.Narrow(limits.Limits{
		ActionTypes: []string{}, Models: []string{"small-2"}, Autonomy: limits.Assist, MaxRuntime: "PT90M",
		MaxSteps: 40, MaxSessions: 2, Contacts: []string{"scheduling"},
	}, true)
	want := limits.Limits{
		ActionTypes: []string{}, Tools: []string{}, Models: []string{"small-2"},
		DataClasses: []string{"public", "internal"}, Autonomy: limits.Assist, MaxRuntime: "PT90M", MaxSteps: 40,
		MaxSessions: 2, Contacts: []string{"scheduling"}, RuleOfTwo: []string{"sensitive_data"},
	}
	if err != nil || !reflect.DeepEqual(made, want) {
		t.Fatalf("%+v, %v", made, err)
	}
	if _, err := made.Narrow(limits.Limits{Contacts: []string{"scheduling", "hr"}}, true); err == nil {
		t.Error("contacts grow after somebody has set them")
	}
}

func TestLimitsAreNeverWider(t *testing.T) {
	for limit, wanted := range map[string]limits.Limits{
		"action_types":     {ActionTypes: []string{"mail.send", "payment.create"}},
		"tools":            {Tools: []string{"mail"}},
		"models":           {Models: []string{"large-4"}},
		"data_classes":     {DataClasses: []string{"confidential"}},
		"autonomy_ceiling": {Autonomy: limits.Unattended},
		"max_runtime":      {MaxRuntime: "PT2H1S"},
		"max_steps":        {MaxSteps: 41},
		"rule_of_two":      {RuleOfTwo: []string{"external_effect"}},
	} {
		_, err := declared.Narrow(wanted, true)
		var fault *limits.Fault
		if !errors.As(err, &fault) || fault.Limit != limit {
			t.Errorf("%s: %v", limit, err)
		}
	}
}

func TestAKindHasOnlyItsOwnLimits(t *testing.T) {
	model := limits.Limits{DataClasses: []string{"public"}}
	for limit, wanted := range map[string]limits.Limits{
		"tools":            {Tools: []string{}},
		"contacts":         {Contacts: []string{}},
		"autonomy_ceiling": {Autonomy: limits.Assist},
		"max_runtime":      {MaxRuntime: "PT1S"},
		"max_steps":        {MaxSteps: 1},
		"max_sessions":     {MaxSessions: 1},
	} {
		_, err := model.Narrow(wanted, false)
		var fault *limits.Fault
		if !errors.As(err, &fault) || fault.Limit != limit {
			t.Errorf("%s: %v", limit, err)
		}
	}
}

func TestDurationsAreCompared(t *testing.T) {
	for _, one := range []struct {
		has, wanted limits.Duration
		fits        bool
	}{
		{"P1D", "PT24H", true}, {"PT1H", "PT60M", true}, {"P1DT1S", "PT1440M", true}, {"PT59M", "PT1H", false},
		{"PT1H", "PT0S", false}, {"PT1H", "P1Y", false}, {"P99999D", "PT999999S", false},
	} {
		_, err := limits.Limits{MaxRuntime: one.has}.Narrow(limits.Limits{MaxRuntime: one.wanted}, true)
		if (err == nil) != one.fits {
			t.Errorf("%s within %s: %v", one.wanted, one.has, err)
		}
	}
}
