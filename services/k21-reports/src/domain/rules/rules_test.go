package rules

import (
	"errors"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// about returns a rule for a kind of signals.
func about(kind signals.Kind, consequences ...Consequence) Rule {
	return Rule{ID: "one", Pattern: Pattern{Kind: kind}, Severity: High, Consequences: consequences}
}

func TestARuleSaysWhatItLeftOut(t *testing.T) {
	complete, err := about(signals.GuardianBlock, Notify, Halt).halting(signals.Agent).Complete()
	if err != nil {
		t.Fatal(err)
	}
	want := Pattern{Kind: signals.GuardianBlock, Source: "k20", Threshold: 1, WindowHours: 24}
	if complete.Pattern != want {
		t.Errorf("pattern %+v", complete.Pattern)
	}
	if !slices.Equal(complete.Consequences, []Consequence{Halt, Notify}) {
		t.Errorf("the order of consequences says nothing, so it is always the same: %v", complete.Consequences)
	}
}

func TestARuleCountsWhatSeveralComponentsNotice(t *testing.T) {
	complete, err := about(signals.StepRefused, Notify).Complete()
	if err != nil || complete.Pattern.Source != "" {
		t.Errorf("pattern %+v, %v", complete.Pattern, err)
	}
}

// halting returns the rule with the scope of its halt.
func (r Rule) halting(scope signals.Part) Rule {
	r.HaltScope = scope
	return r
}

func TestARuleThatCannotWorkIsRefused(t *testing.T) {
	elsewhere := about(signals.GuardianBlock, Notify)
	elsewhere.Pattern.Source = "k11"
	oneOfSeveral := about(signals.StepRefused, Notify)
	oneOfSeveral.Pattern.Source = "k02"
	for name, rule := range map[string]Rule{
		"a kind that nobody reports":         about("weather", Notify),
		"signals from another component":     elsewhere,
		"only one of several components":     oneOfSeveral,
		"a halt of nothing":                  about(signals.GuardianBlock, Halt),
		"a scope without a halt":             about(signals.GuardianBlock, Notify).halting(signals.Agent),
		"a halt of what no signal names":     about(signals.GuardianBlock, Halt).halting(signals.Tool),
		"a halt after a change of the IDM":   about(signals.TrustAnchorChanged, Halt).halting(signals.Agent),
		"a revalidation without an agent":    about(signals.ToolFailure, Revalidate),
		"a halt because a person reported":   about(signals.Reported, Halt).halting(signals.Agent),
		"a revalidation because K21 says so": about(signals.ConsequenceFailed, Revalidate),
	} {
		var fault *Fault
		if _, err := rule.Complete(); !errors.As(err, &fault) || fault.Rule != "one" || fault.Detail == "" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestARuleOfTheInstallationTakesThePlaceOfOneOfTheProduct(t *testing.T) {
	named := func(id string, severity Severity) Setting {
		rule := about(signals.ToolFailure, Notify)
		rule.ID, rule.Severity = id, severity
		return Setting{Rule: rule, State: Active}
	}
	merged, err := Merge([]Setting{named("b", Low), named("a", Low)}, []Setting{named("c", High), named("b", High)})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, each := range merged {
		got = append(got, each.Rule.ID+" "+string(each.Rule.Severity)+" "+string(each.Origin))
	}
	if want := []string{"a low product", "b high installation", "c high installation"}; !slices.Equal(got, want) {
		t.Errorf("rules %v", got)
	}
	if _, err := Merge(nil, []Setting{named("a", Low), named("a", High)}); err == nil {
		t.Error("two rules with one ID were accepted")
	}
}

func TestSeveritiesHaveAnOrder(t *testing.T) {
	if !Critical.Above(High) || !High.Above(Medium) || !Medium.Above(Low) || Low.Above(Low) || Low.Above(Critical) {
		t.Error("the order is wrong")
	}
}
