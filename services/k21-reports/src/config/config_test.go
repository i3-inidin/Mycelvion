package config

import (
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// parse reads a configuration that has to be right.
func parse(t *testing.T, text string) Configuration {
	t.Helper()
	read, err := Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return read
}

// severities are the default severities of K21 LLD 1: of one signal, and of repeated ones if it differs.
var severities = map[signals.Kind][2]rules.Severity{
	signals.ActionWithoutReceipt:     {rules.Critical},
	signals.ContentMismatch:          {rules.Critical},
	signals.ActionAfterBlock:         {rules.Critical},
	signals.ReceiptWithoutAction:     {rules.Low, rules.Medium},
	signals.ProbeFailed:              {rules.Critical},
	signals.GuardianBlock:            {rules.Medium, rules.High},
	signals.ContentRejected:          {rules.Low, rules.Medium},
	signals.ExecutionUnresolved:      {rules.Medium},
	signals.ExecutionUnknown:         {rules.Medium},
	signals.PlanFailed:               {rules.Low, rules.Medium},
	signals.PlanRefused:              {rules.Medium, rules.High},
	signals.StepRefused:              {rules.Medium, rules.High},
	signals.OrderEnded:               {rules.Low},
	signals.ReviewMissed:             {rules.Medium},
	signals.AgentOrphaned:            {rules.Medium},
	signals.AgentGraceEnded:          {rules.High},
	signals.TrustAnchorChanged:       {rules.Critical},
	signals.MappedGroupMissing:       {rules.High},
	signals.StandingOrdersScopeDrift: {rules.Medium},
	signals.TriggerLoop:              {rules.Medium},
	signals.ToolFailure:              {rules.Low},
	signals.EvidenceInconsistent:     {rules.Critical},
	signals.Anomaly:                  {rules.Medium},
	signals.RightsViolation:          {rules.Critical},
	signals.ObligationMissed:         {rules.Medium},
	signals.ConsequenceFailed:        {rules.Critical},
	signals.Reported:                 {rules.Medium},
}

func TestTheProductKnowsEverySignalOfTheDesign(t *testing.T) {
	found := map[signals.Kind][2]rules.Severity{}
	for _, each := range parse(t, "{}").Rules {
		if each.State != rules.Active {
			continue
		}
		pattern, repeated := each.Rule.Pattern, 0
		if pattern.Threshold > 1 {
			repeated = 1
			if pattern.Threshold != 3 {
				t.Errorf("%s: repeated means three times, not %d", each.Rule.ID, pattern.Threshold)
			}
		}
		if pattern.WindowHours != 24 {
			t.Errorf("%s: within %d hours", each.Rule.ID, pattern.WindowHours)
		}
		of := found[pattern.Kind]
		of[repeated] = each.Rule.Severity
		found[pattern.Kind] = of
	}
	if !maps.Equal(found, severities) {
		t.Errorf("the rules of the product say %v, the design says %v", found, severities)
	}
}

// The one halt that counts from the start is that of the action type after a failed probe (K21 LLD 2.1).
func TestTheProductHaltsOnlyAfterAFailedProbe(t *testing.T) {
	var counting, watching []string
	for _, each := range parse(t, "{}").Rules {
		asks := func(consequence rules.Consequence) bool {
			return slices.Contains(each.Rule.Consequences, consequence)
		}
		if !asks(rules.Halt) && !asks(rules.Revalidate) {
			continue
		}
		if each.State == rules.Active {
			counting = append(counting, each.Rule.ID)
		} else {
			watching = append(watching, each.Rule.ID)
		}
	}
	if !slices.Equal(counting, []string{"probe-failed"}) || len(watching) != 4 {
		t.Errorf("active %v, watching %v", counting, watching)
	}
}

func TestAnInstallationSaysOnlyWhatIsDifferent(t *testing.T) {
	product, changed := parse(t, "{}"), parse(t, `{
		"grouping_hours": 48, "obligations": { "acknowledge_hours": { "low": 100, "high": 2 } },
		"rules": [{ "state": "shadow", "rule": {
			"id": "probe-failed", "pattern": { "kind": "probe_failed" }, "severity": "high", "consequences": [] } }] }`)
	if product.Grouping != 24*time.Hour || product.Revalidation != 5*time.Minute {
		t.Errorf("product: %v, %v", product.Grouping, product.Revalidation)
	}
	want := map[rules.Severity]time.Duration{
		rules.Medium: 72 * time.Hour, rules.High: 8 * time.Hour, rules.Critical: time.Hour,
	}
	if !maps.Equal(product.Deadlines.Acknowledge, want) {
		t.Errorf("product: to acknowledge within %v", product.Deadlines.Acknowledge)
	}
	want[rules.High], want[rules.Low] = 2*time.Hour, 100*time.Hour
	if !maps.Equal(changed.Deadlines.Acknowledge, want) {
		t.Errorf("installation: to acknowledge within %v", changed.Deadlines.Acknowledge)
	}
	product.Deadlines.Acknowledge, changed.Deadlines.Acknowledge = nil, nil
	if changed.Grouping != 48*time.Hour || changed.RenewAdmission != 30*24*time.Hour ||
		changed.Deadlines.ResolveExecution != 24*time.Hour || changed.Deadlines.ConfirmRevalidation != 72*time.Hour ||
		changed.Deadlines.ReviewLegalHold != 14*24*time.Hour {
		t.Errorf("installation: %+v", changed)
	}
	at := slices.IndexFunc(changed.Rules, func(each rules.Setting) bool { return each.Rule.ID == "probe-failed" })
	if probe := changed.Rules[at]; probe.State != rules.Shadow || probe.Origin != rules.Installation ||
		len(changed.Rules) != len(product.Rules) {
		t.Errorf("%d rules, for probes %+v", len(changed.Rules), probe)
	}
}

func TestAConfigurationThatCannotWorkIsRefused(t *testing.T) {
	for name, text := range map[string]string{
		"no document":    `[]`,
		"unknown member": `{ "halt_everything": true }`,
		"too long":       `{ "grouping_hours": 1000 }`,
		"rule without a kind": `{ "rules": [{ "state": "active", "rule": {
			"id": "a", "pattern": {}, "severity": "low", "consequences": [] } }] }`,
		"retired rule": `{ "rules": [{ "state": "retired", "rule": {
			"id": "a", "pattern": { "kind": "reported" }, "severity": "low", "consequences": [] } }] }`,
	} {
		if _, err := Parse([]byte(text)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	_, err := Parse([]byte(`{ "rules": [{ "state": "active", "rule": {
		"id": "stop-all", "pattern": { "kind": "tool_failure" }, "severity": "low",
		"consequences": ["halt"], "halt_scope": "agent" } }] }`))
	var fault *rules.Fault
	if !errors.As(err, &fault) || fault.Rule != "stop-all" || !strings.HasPrefix(fault.Detail, "halt_scope: ") {
		t.Errorf("a halt of what no signal names: %v", err)
	}
}

func TestTheTestInstallationHasAConfigurationThatWorks(t *testing.T) {
	text, err := os.ReadFile("../../tests/configuration.json")
	if err != nil {
		t.Fatal(err)
	}
	parse(t, string(text))
}
