// Tests of halts that rules ask for, with K14's answers and events (K21 LLD 2).

package main

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/incidents"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/rules"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/signals"
)

// order is what K14 gets.
type order struct {
	Key    string `json:"-"`
	Scope  string `json:"scope"`
	Target string `json:"target"`
	Effect string `json:"effect"`
	Reason struct {
		Code string `json:"code"`
		Text string `json:"text"`
	} `json:"reason"`
	// person says that the order came with somebody's token.
	person bool
}

// brakes plays K14: nothing is halted, and it takes orders or answers with an error.
type brakes struct {
	catalogue *problem.Catalogue

	mu     sync.Mutex
	fault  string
	orders []order
	halts  map[string]wire.ID
}

// startBrakes starts it and returns the setting with its address.
func startBrakes(t *testing.T, kernel *trusttest.Kernel) (*brakes, map[string]string) {
	t.Helper()
	made := &brakes{catalogue: servicetest.Catalogue(t, "k14"), halts: map[string]wire.ID{}}
	return made, map[string]string{"K14_ADDRESS": kernel.Serve("k14", server.Settings{
		Catalogue: made.catalogue, Verifier: kernel.Issuer.Verifier("k14"),
		Provided: []server.Provided{{Contract: halt.Contract, Handlers: server.Handlers{
			"orderHalt": made.order, "getState": made.state, "streamState": made.stream,
		}}},
	})}
}

// nothing is the halt state of an installation without a halt.
func nothing() map[string]any {
	return map[string]any{"version": 1, "issued": wire.Now(), "halts": []any{}}
}

func (b *brakes) state(context.Context, *server.Request) (*server.Answer, error) {
	return server.JSON(http.StatusOK, nothing()), nil
}

func (b *brakes) stream(context.Context, *server.Request) (*server.Answer, error) {
	return server.Stream(func(events *server.Events) error {
		for events.Context().Err() == nil {
			if err := events.Send("state", nothing()); err != nil {
				return err
			}
			select {
			case <-events.Context().Done():
			case <-time.After(5 * time.Second):
			}
		}
		return nil
	}), nil
}

// order takes an order. One with a key that it knows is the same halt.
func (b *brakes) order(_ context.Context, request *server.Request) (*server.Answer, error) {
	got := order{Key: request.Header.Get("Idempotency-Key"), person: request.Call.Token != nil}
	if err := request.Decode(&got); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.orders = append(b.orders, got)
	if b.fault != "" {
		return nil, b.catalogue.New(b.fault)
	}
	if b.halts[got.Key] == "" {
		b.halts[got.Key] = wire.NewID()
	}
	return server.JSON(http.StatusCreated, map[string]any{
		"id": b.halts[got.Key], "scope": got.Scope, "target": got.Target, "effect": got.Effect,
		"reason": got.Reason, "state": "active", "authors": []string{"s-k21"}, "created": wire.Now(),
	}), nil
}

// answer lets K14 answer orders with an error, or take them when it is empty.
func (b *brakes) answer(fault string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fault = fault
}

// got returns the orders so far.
func (b *brakes) got() []order {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.orders)
}

// unproven is an action of the agent that has no receipt; a rule of the installation halts the tool for it.
func unproven() map[string]any {
	return map[string]any{
		"tool": "crm", "finding": "action_without_receipt", "action": "record.change", "agent": agent,
		"evidence": proof,
	}
}

// halted waits until the halt of the one incident of a kind has come to a state, and returns both.
func (s *stage) halted(kind signals.Kind, state incidents.Progress) (incidents.Incident, incidents.Taken) {
	s.t.Helper()
	var about incidents.Incident
	var found incidents.Taken
	s.wait(string(kind)+", halt "+string(state), func() bool {
		for _, about = range s.listed(admin, nil) {
			if about.Kind != kind {
				continue
			}
			found, _ = about.Consequence(func(each incidents.Taken) bool { return each.Consequence == rules.Halt })
			return found.State == state
		}
		return false
	})
	return about, found
}

func TestACriticalFindingHaltsTheTool(t *testing.T) {
	stage, traffic := startWithEvents(t)
	traffic.tell("k11", "k11.reconciliation.finding", unproven())
	about, taken := stage.halted(signals.ActionWithoutReceipt, incidents.Done)
	orders := stage.brakes.got()
	if len(orders) != 1 || orders[0].Scope != "tool" || orders[0].Target != "crm" || orders[0].Effect != "stop" ||
		orders[0].Key != string(taken.ID) || orders[0].Reason.Code != "incident" || orders[0].person {
		t.Fatalf("orders %+v", orders)
	}
	if about.Severity != rules.Critical || taken.Halt == "" || taken.Attempts != 1 {
		t.Errorf("incident %+v", about)
	}
	told := func(state string) func() bool {
		return func() bool {
			return slices.ContainsFunc(traffic.told("k21.incident.consequence"), func(data map[string]any) bool {
				return data["consequence"] == "halt" && data["state"] == state && data["halt"] == string(taken.Halt)
			})
		}
	}
	stage.wait("the event about the halt", told("done"))
	traffic.tell("k14", "k14.released", map[string]any{"halt": taken.Halt, "observation_until": wire.Now()})
	stage.wait("the event about its end", told("ended"))
	want := []string{
		"opened critical", "consequence critical notify requested", "consequence critical halt requested",
		"consequence critical halt done", "consequence critical halt ended",
	}
	if found := stage.changes(signals.ActionWithoutReceipt); !slices.Equal(slices.Sorted(slices.Values(found)),
		slices.Sorted(slices.Values(want))) {
		t.Errorf("proven %q", found)
	}
}

func TestAFailedProbeHaltsItsActionType(t *testing.T) {
	stage, traffic := startWithEvents(t)
	probe := everySignal()[4]
	traffic.tell(probe.from, probe.event, probe.data)
	_, taken := stage.halted(signals.ProbeFailed, incidents.Done)
	if taken.Scope != signals.ActionType || taken.Target != "mail.send" {
		t.Errorf("halt %+v", taken)
	}
}

func TestAHaltWaitsForK14AndIsAnIncidentUntilThen(t *testing.T) {
	stage, traffic := startWithEvents(t)
	stage.brakes.answer("halted.provider")
	traffic.tell("k11", "k11.reconciliation.finding", unproven())
	stage.wait("the incident about it", func() bool { return len(stage.changes(signals.ConsequenceFailed)) > 0 })
	if found := stage.changes(signals.ConsequenceFailed); found[0] != "opened critical" {
		t.Errorf("proven %q", found)
	}
	_, taken := stage.halted(signals.ActionWithoutReceipt, incidents.Requested)
	if taken.Code != "k14.halted.provider" || taken.Halt != "" {
		t.Errorf("halt %+v", taken)
	}
	stage.wait("further orders", func() bool { return len(stage.brakes.got()) > 2 })
	stage.brakes.answer("")
	_, after := stage.halted(signals.ActionWithoutReceipt, incidents.Done)
	if after.ID != taken.ID || after.Halt == "" || after.Code != "" {
		t.Errorf("halt %+v", after)
	}
	for _, each := range stage.brakes.got() {
		if each.Key != string(taken.ID) {
			t.Errorf("another key: %+v", each)
		}
	}
	failures := stage.count("SELECT count(*) FROM signal WHERE content ->> 'kind' = 'consequence_failed'")
	if failures != 1 {
		t.Errorf("%d signals about the failure", failures)
	}
}

func TestAHaltThatK14RefusesHasFailed(t *testing.T) {
	stage, traffic := startWithEvents(t)
	stage.brakes.answer("conflict.idempotency")
	traffic.tell("k11", "k11.reconciliation.finding", unproven())
	about, taken := stage.halted(signals.ActionWithoutReceipt, incidents.Failed)
	if taken.Code != "k14.conflict.idempotency" || len(stage.brakes.got()) != 1 {
		t.Errorf("halt %+v after %d orders", taken, len(stage.brakes.got()))
	}
	stage.wait("the incident about it", func() bool {
		return slices.ContainsFunc(stage.listed(owner, nil), func(each incidents.Incident) bool {
			return each.Kind == signals.ConsequenceFailed && each.Severity == rules.Critical &&
				each.Reference == string(about.ID)
		})
	})
}
