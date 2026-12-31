package desk

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

const agent wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp41"

// noon is the time of the first signal in the tests.
var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// hourly and daily are the times of the tests, with different windows for grouping.
var (
	hourly = Times{Grouping: time.Hour, Block: 5 * time.Minute}
	daily  = Times{Grouping: 24 * time.Hour, Block: 5 * time.Minute}
)

// registered is the entry in the registry of every agent that somebody answers for.
const registered wire.ID = "0190b7a1-5c1e-7c3a-9d56-3f0a3a5b1c02"

// memory keeps the ledger of a test.
type memory struct {
	rules   []rules.InForce
	steps   []Step
	planned []Work
	owed    []obligations.Obligation
	terms   map[wire.ID]Term
}

func (m *memory) Within(_ context.Context, work func(ledger Ledger) error) error {
	before := *m
	err := work(m)
	if err != nil {
		*m = before
	}
	return err
}

func (m *memory) Lock(context.Context, string) error { return nil }

func (m *memory) Known(_ context.Context, signal wire.ID) (bool, error) {
	return slices.ContainsFunc(m.steps, func(each Step) bool { return each.Signal.ID == signal }), nil
}

func (m *memory) RulesFor(_ context.Context, kind signals.Kind) ([]rules.InForce, error) {
	if len(m.rules) == 0 {
		return nil, errors.New("no rules")
	}
	return slices.DeleteFunc(slices.Clone(m.rules), func(each rules.InForce) bool {
		return each.Rule.Pattern.Kind != kind
	}), nil
}

func (m *memory) Earlier(_ context.Context, group string, since time.Time, count int) ([]time.Time, error) {
	var found []time.Time
	for _, each := range slices.Backward(m.steps) {
		if each.Signal.Group() == group && !each.Signal.Time.Before(since) && len(found) < count {
			found = append(found, each.Signal.Time.Time)
		}
	}
	return found, nil
}

func (m *memory) Newest(ctx context.Context, group string) (*incidents.Incident, error) {
	for _, each := range slices.Backward(m.steps) {
		if each.Signal.Group() == group {
			return m.Incident(ctx, each.Incident.ID)
		}
	}
	return nil, nil
}

func (m *memory) Save(_ context.Context, step Step) error {
	m.steps = append(m.steps, step)
	return nil
}

func (m *memory) Incident(_ context.Context, id wire.ID) (*incidents.Incident, error) {
	for _, each := range slices.Backward(m.steps) {
		if each.Incident.ID == id {
			return &each.Incident, nil
		}
	}
	return nil, nil
}

func (m *memory) Hold(ctx context.Context, id wire.ID) (*incidents.Incident, error) {
	return m.Incident(ctx, id)
}

// behind returns the newest state of the incident with a consequence that a condition is true for.
func (m *memory) behind(condition func(incidents.Taken) bool) (*incidents.Incident, error) {
	for _, each := range slices.Backward(m.steps) {
		if _, found := each.Incident.Consequence(condition); found {
			return &each.Incident, nil
		}
	}
	return nil, nil
}

func (m *memory) Behind(_ context.Context, consequence wire.ID) (*incidents.Incident, error) {
	return m.behind(func(each incidents.Taken) bool { return each.ID == consequence })
}

func (m *memory) BehindHalt(_ context.Context, halt wire.ID) (*incidents.Incident, error) {
	return m.behind(func(each incidents.Taken) bool { return each.Halt == halt })
}

func (m *memory) Blocking(_ context.Context, entry wire.ID) ([]wire.ID, error) {
	incident, err := m.behind(func(each incidents.Taken) bool {
		return each.Entry == entry && each.State == incidents.Done
	})
	if err != nil || incident == nil {
		return nil, err
	}
	return []wire.ID{incident.ID}, nil
}

func (m *memory) Change(_ context.Context, incident incidents.Incident, changes []incidents.Change) error {
	m.steps = append(m.steps, Step{Incident: incident, Changes: changes})
	return nil
}

func (m *memory) Keep(ctx context.Context, id wire.ID, taken incidents.Taken) error {
	incident, err := m.Incident(ctx, id)
	if err != nil {
		return err
	}
	next, _ := incident.With(taken, noon)
	return m.Change(ctx, next, nil)
}

func (m *memory) Plan(_ context.Context, duty Duty, about wire.ID, _ time.Time) error {
	m.planned = append(m.planned, Work{Duty: duty, About: about})
	return nil
}

// register is what K02 and K04 know in a test; when it is nil they cannot say anything.
type register map[string]incidents.Answerable

func (r register) WhoAnswers(_ context.Context, _ signals.Part, name string) (incidents.Answerable, error) {
	if r == nil {
		return incidents.Answerable{}, errors.New("no answer")
	}
	return r[name], nil
}

func (r register) Entry(_ context.Context, agent wire.Pseudonym) (wire.ID, error) {
	if r == nil {
		return "", errors.New("no answer")
	}
	if _, known := r[string(agent)]; !known {
		return "", nil
	}
	return registered, nil
}

func (r register) Standing(context.Context, wire.Pseudonym) (Standing, error) {
	if r == nil {
		return Standing{}, errors.New("no answer")
	}
	return Standing{}, nil
}

// registry is a register that also says how K04 sees the agent, or why it cannot say it.
type registry struct {
	register
	standing Standing
	err      error
}

func (r registry) Standing(context.Context, wire.Pseudonym) (Standing, error) {
	return r.standing, r.err
}

// block returns a signal about an action of the agent.
func block(action string, at time.Time) signals.Signal {
	return signals.Signal{
		ID: wire.NewID(), Source: "k20", Kind: signals.GuardianBlock, Time: wire.At(at),
		Subject: signals.Subject{Agent: agent, ActionType: action},
	}
}

// halting is a rule that halts the action type from the second block on.
func halting() rules.InForce {
	return rules.InForce{Version: 1, Setting: rules.Setting{State: rules.Active, Rule: rules.Rule{
		ID: "halting", Pattern: rules.Pattern{Kind: signals.GuardianBlock, Threshold: 2, WindowHours: 24},
		Severity: rules.High, Consequences: []rules.Consequence{rules.Halt}, HaltScope: signals.ActionType,
	}}}
}

// taken lets the signals come and returns what was kept.
func taken(t *testing.T, all ...signals.Signal) []Step {
	t.Helper()
	kept := &memory{rules: []rules.InForce{halting()}}
	for _, each := range all {
		if err := NewIntake(kept, register{}, daily).Take(t.Context(), each); err != nil {
			t.Fatal(err)
		}
	}
	return kept.steps
}

func TestASignalThatComesAgainCountsOnce(t *testing.T) {
	signal := block("mail.send", noon)
	if steps := taken(t, signal, signal); len(steps) != 1 || len(steps[0].Changes) != 1 {
		t.Errorf("steps %+v", steps)
	}
}

func TestSignalsOfAGroupShareAnIncidentForAWhile(t *testing.T) {
	steps := taken(t, block("mail.send", noon), block("mail.send", noon.Add(20*time.Hour)),
		block("mail.send", noon.Add(45*time.Hour)))
	first, second, third := steps[0].Incident, steps[1].Incident, steps[2].Incident
	if first.ID != second.ID || second.Severity != rules.High || len(second.Consequences) != 1 {
		t.Errorf("the second signal: %+v after %+v", second, first)
	}
	if third.ID == second.ID || third.Severity != rules.Low || third.Signals != 1 {
		t.Errorf("a signal a day later %+v", third)
	}
}

func TestAConsequenceWithoutATargetIsAnIncidentOfItsOwn(t *testing.T) {
	steps := taken(t, block("", noon), block("", noon))
	if len(steps) != 3 {
		t.Fatalf("%d steps", len(steps))
	}
	about, failure := steps[1].Incident, steps[2]
	if halt := about.Consequences[0]; halt.State != incidents.Failed || halt.Code == "" {
		t.Errorf("the halt %+v", halt)
	}
	if failure.Signal.Kind != signals.ConsequenceFailed || failure.Incident.ID == about.ID ||
		failure.Signal.Reference != string(about.ID) {
		t.Errorf("the failure %+v", failure)
	}
}

func TestWithoutRulesASignalHasToComeAgain(t *testing.T) {
	kept := &memory{}
	err := NewIntake(kept, register{}, hourly).Take(t.Context(), block("mail.send", noon))
	if err == nil || len(kept.steps) != 0 {
		t.Errorf("error %v, kept %+v", err, kept.steps)
	}
}
