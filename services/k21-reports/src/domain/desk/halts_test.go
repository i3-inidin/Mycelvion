package desk

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// brake is K14 in a test. It remembers the orders and answers with an error if it has one.
type brake struct {
	fault  error
	over   bool
	orders []Order
}

func (b *brake) Halt(_ context.Context, order Order) (Ordered, error) {
	b.orders = append(b.orders, order)
	return Ordered{Halt: order.Key, Over: b.over}, b.fault
}

// noAnswer and no are what K14 says when it is away and when it refuses.
var (
	noAnswer = &NotTaken{Code: "k14.halted.no_majority", Cause: errors.New("away")}
	no       = &NotTaken{Code: "k14.conflict.halt_limit", Final: true, Cause: errors.New("too many")}
)

// ordering returns a ledger with an incident that has just asked for a halt, and the work this makes.
func ordering(t *testing.T) (*memory, Work) {
	t.Helper()
	kept := &memory{rules: []rules.InForce{halting()}}
	for range 2 {
		if err := NewIntake(kept, known, 24*time.Hour).Take(t.Context(), block("mail.send", time.Now())); err != nil {
			t.Fatal(err)
		}
	}
	if len(kept.planned) != 1 || kept.planned[0].Duty != OrderHalt {
		t.Fatalf("planned %+v", kept.planned)
	}
	return kept, kept.planned[0]
}

// state returns the halt of a ledger, and how many incidents about failures it has.
func (m *memory) state(t *testing.T, work Work) (incidents.Taken, int) {
	t.Helper()
	incident, err := m.Behind(t.Context(), work.About)
	if err != nil || incident == nil {
		t.Fatalf("incident %v, %v", incident, err)
	}
	failures := 0
	for _, each := range m.steps {
		if each.Signal.Kind == signals.ConsequenceFailed {
			failures++
		}
	}
	halt, _ := incident.Consequence(func(each incidents.Taken) bool { return each.ID == work.About })
	return halt, failures
}

func TestAHaltIsInForceWhenK14HasAnswered(t *testing.T) {
	kept, work := ordering(t)
	if halt, _ := kept.state(t, work); halt.State != incidents.Requested {
		t.Errorf("before the order: %+v", halt)
	}
	asked := &brake{}
	result, err := NewDuties(NewIntake(kept, known, time.Hour), asked).Do(t.Context(), kept, work)
	if err != nil || result != (Result{}) || len(asked.orders) != 1 {
		t.Fatalf("result %+v, %v, orders %+v", result, err, asked.orders)
	}
	order := asked.orders[0]
	if order.Key != work.About || order.Scope != signals.ActionType || order.Target != "mail.send" {
		t.Errorf("order %+v", order)
	}
	halt, failures := kept.state(t, work)
	if halt.State != incidents.Done || halt.Halt != order.Key || failures != 0 {
		t.Errorf("halt %+v, %d failures", halt, failures)
	}
}

func TestAnOrderWithoutAnAnswerIsAnIncidentAndIsRepeated(t *testing.T) {
	kept, work := ordering(t)
	asked := &brake{fault: noAnswer}
	duties := NewDuties(NewIntake(kept, known, time.Hour), asked)
	for attempt := range 3 {
		work.Attempts = attempt
		result, err := duties.Do(t.Context(), kept, work)
		if err != nil || result.Again != haltPauses[attempt] || result.Reason == nil {
			t.Fatalf("attempt %d: %+v, %v", attempt, result, err)
		}
		halt, failures := kept.state(t, work)
		if halt.State != incidents.Requested || halt.Code != noAnswer.Code || halt.Attempts != attempt+1 ||
			failures != 1 {
			t.Errorf("attempt %d: %+v, %d failures", attempt, halt, failures)
		}
	}
	asked.fault = nil
	if result, err := duties.Do(t.Context(), kept, work); err != nil || result != (Result{}) {
		t.Errorf("when K14 is back: %+v, %v", result, err)
	}
	if halt, _ := kept.state(t, work); halt.State != incidents.Done || halt.Code != "" {
		t.Errorf("halt %+v", halt)
	}
	for _, order := range asked.orders {
		if order.Key != work.About {
			t.Errorf("another key: %+v", order)
		}
	}
}

func TestAnOrderIsNotRepeatedForever(t *testing.T) {
	for name, one := range map[string]struct {
		change   func(incident *incidents.Incident)
		fault    error
		orders   int
		code     string
		failures int
	}{
		"K14 says no": {func(*incidents.Incident) {}, no, 1, no.Code, 1},
		"K14 has forgotten the key": {func(incident *incidents.Incident) {
			incident.Consequences[0].Created = wire.At(time.Now().Add(-25 * time.Hour))
		}, nil, 0, "", 1},
		"somebody has closed the incident": {func(incident *incidents.Incident) {
			incident.State = incidents.Closed
		}, nil, 0, "", 0},
	} {
		kept, work := ordering(t)
		one.change(&kept.steps[len(kept.steps)-1].Incident)
		asked := &brake{fault: one.fault}
		result, err := NewDuties(NewIntake(kept, known, time.Hour), asked).Do(t.Context(), kept, work)
		halt, failures := kept.state(t, work)
		if err != nil || result != (Result{}) || len(asked.orders) != one.orders || halt.State != incidents.Failed ||
			halt.Code != one.code || failures != one.failures {
			t.Errorf("%s: %+v, %v, %d orders, %d failures", name, halt, err, len(asked.orders), failures)
		}
	}
}

func TestAHaltEndsWhenSomebodyReleasesIt(t *testing.T) {
	kept, work := ordering(t)
	taking := NewIntake(kept, known, time.Hour)
	if _, err := NewDuties(taking, &brake{}).Do(t.Context(), kept, work); err != nil {
		t.Fatal(err)
	}
	for _, inForce := range []bool{false, true} {
		want := map[bool]incidents.Progress{false: incidents.Ended, true: incidents.Done}[inForce]
		before := len(kept.steps)
		for range 2 {
			if err := taking.Halted(t.Context(), work.About, inForce); err != nil {
				t.Fatal(err)
			}
		}
		if halt, _ := kept.state(t, work); halt.State != want || len(kept.steps) != before+1 {
			t.Errorf("in force %t: %+v after %d changes", inForce, halt, len(kept.steps)-before)
		}
	}
	if err := taking.Halted(t.Context(), wire.NewID(), false); err != nil {
		t.Errorf("a halt of somebody else: %v", err)
	}
}
