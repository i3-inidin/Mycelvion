package incidents

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

const (
	agent wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp41"
	owner wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp42"
)

// noon is the time of the first signal in the tests.
var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// blocked returns the signal of a guardian that it blocked an action of the agent.
func blocked(action string, at time.Time) signals.Signal {
	return signals.Signal{
		ID: wire.NewID(), Source: "k20", Kind: signals.GuardianBlock, Time: wire.At(at),
		Subject:  signals.Subject{Agent: agent, ActionType: action},
		Evidence: []wire.EvidenceRef{{Sequence: 7, Hash: wire.SHA256([]byte(action))}},
	}
}

// says returns what rules say: a severity, and consequences of one rule.
func says(severity rules.Severity, consequences ...rules.Consequence) rules.Outcome {
	made := rules.Outcome{Severity: severity, Applied: []string{"one@1"}}
	for _, each := range consequences {
		reaction := rules.Reaction{Consequence: each, Rule: "one@1"}
		if each == rules.Halt {
			reaction.Scope = signals.ActionType
		}
		made.Reactions = append(made.Reactions, reaction)
	}
	return made
}

// told writes changes in one line.
func told(changes []Change) string {
	made := make([]string, len(changes))
	for index, each := range changes {
		made[index] = string(each.What)
		if each.What == HadConsequence {
			taken := each.Taken
			made[index] = strings.TrimRight(fmt.Sprintf("%s %s %s", taken.Consequence, taken.State, taken.Target), " ")
		}
	}
	return strings.Join(made, ", ")
}

func TestTheFirstSignalOpensAnIncident(t *testing.T) {
	signal := blocked("mail.send", noon)
	begun := Begin(signal, Answerable{People: []wire.Pseudonym{owner}, Area: "works"}, noon.Add(time.Second))
	outcome := says(rules.Medium, rules.Notify)
	outcome.Watching = []string{"later@1"}
	incident, changes := begun.Take(signal, outcome, noon.Add(time.Second))
	if incident.State != Open || incident.Severity != rules.Medium || incident.Signals != 1 ||
		incident.Area != "works" || incident.Agent != agent ||
		!slices.Equal(incident.Owners, []wire.Pseudonym{owner}) ||
		!slices.Equal(incident.Watching, []string{"later@1"}) || incident.LastSignal != signal.Time {
		t.Errorf("incident %+v", incident)
	}
	if got := told(changes); got != "opened, notify requested" {
		t.Errorf("changes: %s", got)
	}
	if !slices.Equal(changes[0].Signals, signal.Evidence) || changes[1].Taken.Rule != "one@1" {
		t.Errorf("changes %+v", changes)
	}
}

// Each step adds one signal to the incident of the step before.
func TestWhatFollowsFromFurtherSignals(t *testing.T) {
	var incident Incident
	for index, step := range []struct {
		name    string
		action  string
		outcome rules.Outcome
		changes string
	}{
		{"first", "mail.send", says(rules.Medium, rules.Notify), "opened, notify requested"},
		{"more of the same", "mail.send", says(rules.Medium, rules.Notify), ""},
		{
			"worse", "mail.send", says(rules.High, rules.Notify, rules.Halt),
			"escalated, notify requested, halt requested mail.send",
		},
		{"less bad", "mail.send", says(rules.Low, rules.Notify, rules.Halt), ""},
		{"another target", "file.write", says(rules.High, rules.Halt), "halt requested file.write"},
		{"the agent", "file.write", says(rules.High, rules.Revalidate), "revalidate requested " + string(agent)},
		{"nothing to halt", "", says(rules.High, rules.Halt), "halt failed"},
		{"still nothing to halt", "", says(rules.High, rules.Halt), ""},
	} {
		signal := blocked(step.action, noon.Add(time.Duration(index)*time.Minute))
		if index == 0 {
			incident = Begin(signal, Answerable{}, noon)
		}
		next, changes := incident.Take(signal, step.outcome, noon)
		if got := told(changes); got != step.changes {
			t.Errorf("%s: %q instead of %q", step.name, got, step.changes)
		}
		incident = next
	}
	if incident.Severity != rules.High || incident.Signals != 8 || incident.ActionType != "" ||
		len(incident.Consequences) != 6 {
		t.Errorf("incident %+v", incident)
	}
	if last := incident.Consequences[5]; last.State != Failed || last.Code != noTarget {
		t.Errorf("a halt without a target %+v", last)
	}
}

func TestAReleasedHaltCanFollowAgain(t *testing.T) {
	signal := blocked("mail.send", noon)
	incident, _ := Begin(signal, Answerable{}, noon).Take(signal, says(rules.High, rules.Halt), noon)
	incident.Consequences[0].State = Done
	if _, changes := incident.Take(signal, says(rules.High, rules.Halt), noon); len(changes) != 0 {
		t.Errorf("a halt in force: %s", told(changes))
	}
	incident.Consequences[0].State = Ended
	next, changes := incident.Take(signal, says(rules.High, rules.Halt), noon)
	if got := told(changes); got != "halt requested mail.send" {
		t.Errorf("a released halt: %s", got)
	}
	if len(next.Consequences) != 2 || len(incident.Consequences) != 1 {
		t.Errorf("the incident before has changed: %+v", incident)
	}
}

func TestSignalsJoinAnIncidentThatIsNeitherOldNorClosed(t *testing.T) {
	incident := &Incident{State: Acknowledged, LastSignal: wire.At(noon)}
	if !incident.Takes(blocked("mail.send", noon.Add(24*time.Hour)), 24*time.Hour) {
		t.Error("at the end of the window it is the same incident")
	}
	if incident.Takes(blocked("mail.send", noon.Add(24*time.Hour+time.Second)), 24*time.Hour) {
		t.Error("after the window it is a new one")
	}
	if incident.State = Closed; incident.Takes(blocked("mail.send", noon), 24*time.Hour) {
		t.Error("a closed incident takes no more signals")
	}
	if (*Incident)(nil).Takes(blocked("mail.send", noon), 24*time.Hour) {
		t.Error("without an incident there is nothing to join")
	}
}

func TestOperationsHearsOfWhatNobodyElseCanHandle(t *testing.T) {
	answered := Incident{Kind: signals.GuardianBlock, Severity: rules.High, Owners: []wire.Pseudonym{owner}}
	unknown, critical, orphaned, nobody := answered, answered, answered, answered
	unknown.OwnersUnknown, critical.Severity = true, rules.Critical
	orphaned.Kind, nobody.Owners = signals.AgentOrphaned, nil
	for name, incident := range map[string]Incident{
		"unknown": unknown, "critical": critical, "orphaned": orphaned, "nobody": nobody,
	} {
		if !incident.ForOperations() {
			t.Errorf("%s: operations hears nothing", name)
		}
	}
	if answered.ForOperations() {
		t.Error("an incident with an owner needs nobody else")
	}
}

func TestAFailedConsequenceIsASignal(t *testing.T) {
	incident := Incident{ID: wire.NewID(), Subject: signals.Subject{Agent: agent, Reference: "x", Area: "works"}}
	signal := incident.Failure(Taken{Consequence: rules.Halt, Code: "k14.halted.no_majority"}, noon)
	if signal.Kind != signals.ConsequenceFailed || signal.Reference != string(incident.ID) || signal.Agent != agent ||
		signal.Area != "works" || !slices.Equal(signal.Codes, []string{"halt", "k14.halted.no_majority"}) {
		t.Errorf("signal %+v", signal)
	}
}
