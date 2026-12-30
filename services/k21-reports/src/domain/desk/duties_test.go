package desk

import (
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

const anna wire.Pseudonym = "p-aaaaaaaaaaaaaaaaaaaaaaaaaa"

// known is what K02 says of the agent.
var known = register{string(agent): {People: []wire.Pseudonym{anna}, Area: "works"}}

// telling is a rule that tells people of every block.
func telling() rules.InForce {
	return rules.InForce{Version: 1, Setting: rules.Setting{State: rules.Active, Rule: rules.Rule{
		ID: "telling", Pattern: rules.Pattern{Kind: signals.GuardianBlock, Threshold: 1, WindowHours: 24},
		Severity: rules.Medium, Consequences: []rules.Consequence{rules.Notify},
	}}}
}

func TestAnIncidentNamesThoseWhoAnswerForItsAgent(t *testing.T) {
	kept := &memory{rules: []rules.InForce{telling()}}
	if err := NewIntake(kept, known, time.Hour).Take(t.Context(), block("mail.send", noon)); err != nil {
		t.Fatal(err)
	}
	made := kept.steps[0].Incident
	if !slices.Equal(made.Owners, []wire.Pseudonym{anna}) || made.Area != "works" || made.OwnersUnknown ||
		made.ForOperations() || len(kept.planned) != 0 {
		t.Errorf("incident %+v, planned %+v", made, kept.planned)
	}
}

// unanswered returns a ledger with an incident that opened while nobody could say who answers for it,
// and the work that was planned.
func unanswered(t *testing.T) (*memory, Work) {
	t.Helper()
	kept := &memory{rules: []rules.InForce{telling()}}
	if err := NewIntake(kept, register(nil), time.Hour).Take(t.Context(), block("mail.send", noon)); err != nil {
		t.Fatal(err)
	}
	opened := kept.steps[0].Incident
	want := Work{Duty: AskWho, About: opened.ID}
	if !opened.OwnersUnknown || !opened.ForOperations() || !slices.Equal(kept.planned, []Work{want}) {
		t.Fatalf("incident %+v, planned %+v", opened, kept.planned)
	}
	return kept, want
}

// asking returns the duties when a register says who answers.
func asking(kept *memory, says register) *Duties {
	return NewDuties(NewIntake(kept, says, time.Hour), nil)
}

func TestItIsAskedAgainWhileThereIsNoAnswer(t *testing.T) {
	kept, work := unanswered(t)
	result, err := asking(kept, nil).Do(t.Context(), kept, work)
	if err != nil || result.Again != 10*time.Second || result.Reason == nil || len(kept.steps) != 1 {
		t.Errorf("result %+v, %v", result, err)
	}
	work.Attempts = 9
	if result, err = asking(kept, nil).Do(t.Context(), kept, work); err != nil || result.Again != 5*time.Minute {
		t.Errorf("after many attempts: %+v, %v", result, err)
	}
}

func TestPeopleHearOfItAsSoonAsTheyAreKnown(t *testing.T) {
	kept, work := unanswered(t)
	if result, err := asking(kept, known).Do(t.Context(), kept, work); err != nil || result != (Result{}) {
		t.Errorf("result %+v, %v", result, err)
	}
	last := kept.steps[len(kept.steps)-1]
	if last.Incident.OwnersUnknown || len(last.Changes) != 1 ||
		last.Changes[0].Taken.Consequence != rules.Notify || last.Changes[0].Taken.Rule != "telling@1" {
		t.Errorf("after the answer: %+v", last)
	}
}

func TestNobodyIsToldAgainOfWhatTheyKnow(t *testing.T) {
	kept := &memory{rules: []rules.InForce{telling()}}
	if err := NewIntake(kept, known, time.Hour).Take(t.Context(), block("mail.send", noon)); err != nil {
		t.Fatal(err)
	}
	incident := kept.steps[0].Incident
	if _, changes := incident.Answered(known[string(agent)], noon); len(changes) != 0 {
		t.Errorf("told again: %+v", changes)
	}
	incident.State = incidents.Closed
	others := incidents.Answerable{People: []wire.Pseudonym{"p-bbbbbbbbbbbbbbbbbbbbbbbbbb"}}
	if _, changes := incident.Answered(others, noon); len(changes) != 0 {
		t.Errorf("told of a closed incident: %+v", changes)
	}
}
