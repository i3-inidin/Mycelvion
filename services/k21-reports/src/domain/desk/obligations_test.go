package desk

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/obligations"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

const berta wire.Pseudonym = "p-bbbbbbbbbbbbbbbbbbbbbbbbbb"

// limited are times with limits for people.
var limited = Times{Grouping: 24 * time.Hour, Block: 5 * time.Minute, Deadlines: obligations.Deadlines{
	Acknowledge:      map[rules.Severity]time.Duration{rules.Medium: 72 * time.Hour, rules.High: 8 * time.Hour},
	ResolveExecution: 24 * time.Hour, ConfirmRevalidation: 72 * time.Hour,
}}

func (m *memory) Owe(ctx context.Context, owed obligations.Obligation) error {
	at := slices.IndexFunc(m.owed, func(each obligations.Obligation) bool {
		return each.State == obligations.Open && each.Kind == owed.Kind && each.Reference == owed.Reference
	})
	if at >= 0 {
		if !m.owed[at].Due.After(owed.Due.Time) {
			return nil
		}
		m.owed = slices.Delete(slices.Clone(m.owed), at, at+1)
	}
	m.owed = append(slices.Clone(m.owed), owed)
	return m.Plan(ctx, Remind, owed.ID, owed.Due.Time)
}

// mark ends the open obligations that a condition is true for, and reports whether there were any.
func (m *memory) mark(state obligations.State, condition func(obligations.Obligation) bool) (found bool) {
	m.owed = slices.Clone(m.owed)
	for index, each := range m.owed {
		if each.State == obligations.Open && condition(each) {
			m.owed[index].State, found = state, true
		}
	}
	return found
}

func (m *memory) Meet(_ context.Context, kind obligations.Kind, reference string) error {
	m.mark(obligations.Met, func(each obligations.Obligation) bool {
		return each.Kind == kind && each.Reference == reference
	})
	return nil
}

func (m *memory) Miss(_ context.Context, id wire.ID) (bool, error) {
	return m.mark(obligations.Missed, func(each obligations.Obligation) bool { return each.ID == id }), nil
}

func (m *memory) Obligation(ctx context.Context, id wire.ID) (*obligations.Obligation, error) {
	at := slices.IndexFunc(m.owed, func(each obligations.Obligation) bool { return each.ID == id })
	if at < 0 {
		return nil, nil
	}
	found := m.owed[at]
	about, err := m.Incident(ctx, found.Incident)
	if err != nil {
		return nil, err
	}
	found.Agent, found.Tool, found.Area, found.Owners = about.Agent, about.Tool, about.Area, about.Owners
	return &found, nil
}

func (m *memory) OpenAbout(_ context.Context, agent wire.Pseudonym) ([]wire.ID, error) {
	var found []wire.ID
	for _, each := range m.steps {
		if each.Incident.Agent == agent && !slices.Contains(found, each.Incident.ID) {
			found = append(found, each.Incident.ID)
		}
	}
	return found, nil
}

// states returns the kinds of what is owed with their states.
func (m *memory) states() []string {
	var found []string
	for _, each := range m.owed {
		found = append(found, string(each.Kind)+" "+string(each.State))
	}
	return found
}

// severer is a rule that takes the second block for something more severe.
func severer() rules.InForce {
	made := telling()
	made.Rule.ID, made.Rule.Pattern.Threshold, made.Rule.Severity = "severer", 2, rules.High
	return made
}

func TestTheEarlierDayCounts(t *testing.T) {
	kept := &memory{rules: []rules.InForce{telling(), severer()}}
	taking := NewIntake(kept, known, limited)
	for index, want := range []time.Duration{72 * time.Hour, 8 * time.Hour, 8 * time.Hour} {
		if err := taking.Take(t.Context(), block("mail.send", noon.Add(time.Duration(index)*time.Hour))); err != nil {
			t.Fatal(err)
		}
		if len(kept.owed) != 1 || time.Until(kept.owed[0].Due.Time).Round(time.Hour) != want {
			t.Errorf("after signal %d: %+v", index, kept.owed)
		}
	}
	if len(kept.planned) != 2 || kept.planned[1] != (Work{Duty: Remind, About: kept.owed[0].ID}) {
		t.Errorf("planned %+v", kept.planned)
	}
}

func TestWhatNobodyHasDoneIsASignal(t *testing.T) {
	kept := &memory{rules: []rules.InForce{telling()}}
	taking := NewIntake(kept, known, limited)
	if err := taking.Take(t.Context(), block("mail.send", noon)); err != nil {
		t.Fatal(err)
	}
	about, duties := kept.steps[0].Incident.ID, NewDuties(NewIntake(kept, register(nil), limited), nil)
	work := kept.planned[0]
	for range 2 {
		done(t, duties, kept, work)
	}
	if len(kept.steps) != 2 {
		t.Fatalf("steps %+v", kept.steps)
	}
	late := kept.steps[1]
	if late.Signal.Kind != signals.ObligationMissed || late.Signal.Reference != string(about) ||
		!slices.Equal(late.Signal.Codes, []string{"acknowledge_incident"}) ||
		!slices.Equal(late.Incident.Owners, []wire.Pseudonym{anna}) || late.Incident.Area != "works" {
		t.Errorf("signal %+v of %+v", late.Signal, late.Incident)
	}
	if found := kept.states(); !slices.Equal(found, []string{"acknowledge_incident missed"}) {
		t.Errorf("owed %q", found)
	}
}

func TestSomebodyElseTakesOverAnAgent(t *testing.T) {
	kept := &memory{rules: []rules.InForce{telling()}}
	taking := NewIntake(kept, known, limited)
	orphaned := signals.Signal{
		ID: wire.NewID(), Source: "k02", Kind: signals.AgentOrphaned, Time: wire.At(noon),
		Subject: signals.Subject{Agent: agent}, Due: wire.At(noon.Add(14 * 24 * time.Hour)),
	}
	if err := taking.Take(t.Context(), orphaned); err != nil {
		t.Fatal(err)
	}
	if err := taking.Reassigned(t.Context(), agent); err != nil {
		t.Fatal(err)
	}
	if found := kept.states(); !slices.Equal(found, []string{"reassign_agent met"}) {
		t.Errorf("owed %q", found)
	}
	work := kept.planned[len(kept.planned)-1]
	done(t, asking(kept, register{string(agent): {People: []wire.Pseudonym{berta}}}), kept, work)
	now, err := kept.Incident(t.Context(), work.About)
	if err != nil || work.Duty != AskWho || !slices.Equal(now.Owners, []wire.Pseudonym{berta}) {
		t.Errorf("after %+v: %+v, %v", work, now, err)
	}
}

func TestAPassHasToBeConfirmed(t *testing.T) {
	kept, ask, _ := revalidating(t)
	taking, about := NewIntake(kept, known, limited), kept.steps[0].Incident.ID
	passed := func() {
		t.Helper()
		if err := taking.Passed(t.Context(), about, registered, noon); err != nil {
			t.Fatal(err)
		}
	}
	said := func(admission Admission) {
		t.Helper()
		if err := taking.Admitted(t.Context(), admission); err != nil {
			t.Fatal(err)
		}
	}
	done(t, NewDuties(taking, nil), kept, ask)
	if passed(); len(kept.owed) != 0 {
		t.Errorf("before the block: %+v", kept.owed)
	}
	said(Admission{Entry: registered, Blocked: true, Incident: about})
	if passed(); len(kept.owed) != 1 || !kept.owed[0].Due.Equal(noon.Add(72*time.Hour)) {
		t.Errorf("after the pass: %+v", kept.owed)
	}
	said(Admission{Entry: registered, Over: true})
	if found := kept.states(); !slices.Equal(found, []string{"confirm_revalidation met"}) {
		t.Errorf("after the confirmation: %q", found)
	}
	if now, _ := kept.Incident(t.Context(), about); now.State != incidents.Acknowledged {
		t.Errorf("incident %+v", now)
	}
}
