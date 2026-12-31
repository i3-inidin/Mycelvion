// Tests of a rule that belongs to an operator feature, in the running unit (ADR-0028).

package main

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-events/transport"
	"github.com/i3-inidin/Mycelvion/libs/go-features/featurestest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/api"
)

// absences is the feature with which managers read when their people are absent.
const absences = "people.manager-absence-read"

// managers runs the unit with Anna as the manager of Bob.
func managers(t *testing.T, kernel *trusttest.Kernel, settings map[string]string) *stage {
	t.Helper()
	made := start(t, kernel, settings)
	made.directory.change(bob, "manager", anna)
	return made
}

// absent asks whether Anna may read when Bob is absent.
func (s *stage) absent() decision.Decision {
	s.t.Helper()
	decided, err := s.asks(anna).Decide(under(s.t, answering), decision.Question{
		Action: "read", Resource: decision.Resource{Type: "Target", ID: "absence-1", Attributes: map[string]any{
			"area": "default", "data_class": "internal", "kind": "absence", "owner": bob,
		}},
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return decided
}

// becomes asks until the answer is the expected one, and returns it.
func (s *stage) becomes(allowed bool) decision.Decision {
	s.t.Helper()
	for end := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
		decided := s.absent()
		if decided.Allowed() == allowed {
			return decided
		}
		if !time.Now().Before(end) {
			s.t.Fatalf("after %s the answer is still %+v", patience, decided)
		}
	}
}

func TestARuleFollowsTheSwitchOfItsFeature(t *testing.T) {
	kernel := trusttest.New(t)
	carrier := eventstest.Start(t, kernel.Installation, featurestest.Publisher,
		transport.Unit{Workload: "k03", Publishes: api.Events, Watches: watched})
	stage := managers(t, kernel, carrier.Settings())
	stage.switches.Announce(carrier)
	before := stage.absent()
	if before.Allowed() {
		t.Error("a rule applies before anybody has switched its feature on")
	}
	stage.switches.On(absences, "default")
	during := stage.becomes(true)
	if !slices.Equal(during.Rules, []string{"default.team.absence-read"}) ||
		during.PolicyVersion == before.PolicyVersion {
		t.Errorf("while the feature is on: %+v", during)
	}
	stage.switches.Off(absences, "default")
	if after := stage.becomes(false); after.PolicyVersion != before.PolicyVersion {
		t.Errorf("the rules %s instead of %s", after.PolicyVersion, before.PolicyVersion)
	}
}

// Nobody knows whether the feature is on, so it is off, and all other rules go on.
func TestWithoutK18EveryFeatureIsOff(t *testing.T) {
	stage := managers(t, trusttest.New(t), map[string]string{"K18_FEATURES_ADDRESS": "https://" + nobody})
	if decided := stage.absent(); decided.Allowed() {
		t.Errorf("decided %+v", decided)
	}
	decided, err := stage.asks(anna).Decide(under(t, answering), decision.Question{
		Action: "read", Resource: document("doc-1", "g-team"),
	})
	if err != nil || !decided.Allowed() {
		t.Errorf("a rule without a feature: %+v, %v", decided, err)
	}
}
