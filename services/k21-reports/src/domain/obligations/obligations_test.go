package obligations

import (
	"maps"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

const agent = "a-01h2xcejqtf2nbrexx3vqjhp41"

// noon is the time at which the signals of the tests come.
var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// limits are the times of the tests.
var limits = Deadlines{
	Acknowledge:      map[rules.Severity]time.Duration{rules.High: 8 * time.Hour},
	ResolveExecution: 24 * time.Hour, ConfirmRevalidation: 72 * time.Hour, ReviewLegalHold: 14 * 24 * time.Hour,
}

// opened returns an open incident.
func opened(kind signals.Kind, severity rules.Severity) incidents.Incident {
	return incidents.Incident{ID: wire.NewID(), Kind: kind, Severity: severity, State: incidents.Open}
}

func TestWhatHasToBeDoneBecauseOfASignal(t *testing.T) {
	unresolved := signals.Signal{
		Kind: signals.ExecutionUnresolved, Time: wire.At(noon.Add(-time.Hour)),
		Subject: signals.Subject{Reference: "execution"},
	}
	orphaned := signals.Signal{
		Kind: signals.AgentOrphaned, Time: wire.At(noon), Subject: signals.Subject{Agent: agent},
		Due: wire.At(noon.Add(14 * 24 * time.Hour)),
	}
	for name, one := range map[string]struct {
		about   incidents.Incident
		signal  signals.Signal
		severer bool
		want    map[Kind]time.Time
	}{
		"opened": {
			opened(signals.GuardianBlock, rules.High), signals.Signal{}, true,
			map[Kind]time.Time{AcknowledgeIncident: noon.Add(8 * time.Hour)},
		},
		"one more signal":          {opened(signals.GuardianBlock, rules.High), signals.Signal{}, false, nil},
		"nobody has to look at it": {opened(signals.GuardianBlock, rules.Low), signals.Signal{}, true, nil},
		"an execution": {
			opened(signals.ExecutionUnresolved, rules.Low), unresolved, true,
			map[Kind]time.Time{ResolveExecution: noon.Add(23 * time.Hour)},
		},
		"an agent": {
			opened(signals.AgentOrphaned, rules.High), orphaned, false,
			map[Kind]time.Time{ReassignAgent: noon.Add(14 * 24 * time.Hour)},
		},
		"nobody did it":       {opened(signals.ObligationMissed, rules.High), signals.Signal{}, true, nil},
		"K21 could not do it": {opened(signals.ConsequenceFailed, rules.High), signals.Signal{}, true, nil},
	} {
		found := map[Kind]time.Time{}
		for _, each := range limits.Follow(one.about, one.signal, one.severer, noon) {
			found[each.Kind] = each.Due.Time
			if each.State != Open || each.Incident != one.about.ID || each.Reference == "" {
				t.Errorf("%s: %+v", name, each)
			}
		}
		if !maps.EqualFunc(found, one.want, time.Time.Equal) {
			t.Errorf("%s: %v, want %v", name, found, one.want)
		}
	}
}

func TestNobodyHasLookedAtALegalHold(t *testing.T) {
	owed := limits.Review("hold", "works", noon)
	if owed.Kind != ReviewLegalHold || owed.State != Open || owed.Owners == nil || owed.Incident != "" ||
		!owed.Due.Equal(noon.Add(14*24*time.Hour)) {
		t.Errorf("owed %+v", owed)
	}
	late := owed.Late(noon)
	if late.Subject != (signals.Subject{Reference: "hold", Area: "works"}) || late.Codes[0] != "review_legal_hold" {
		t.Errorf("signal %+v", late)
	}
}

func TestAnAcknowledgedIncidentIsNotOwedAgain(t *testing.T) {
	about := opened(signals.GuardianBlock, rules.High)
	about.State = incidents.Acknowledged
	if found := limits.Follow(about, signals.Signal{}, true, noon); len(found) != 0 {
		t.Errorf("owed %+v", found)
	}
}
