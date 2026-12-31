// What the tests of policy sets have in common: two administrators of the area sales, a set of that
// area, and a consumer of the events.

package main

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-events/eventstest"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unittest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/api"
)

const (
	// policies is the subject on which the unit reports steps of policy sets.
	policies = "mycelvion.k03.policies"
	// stranger is somebody K02 does not know.
	stranger wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp43"
)

// policySet is what the tests look at in an answer.
type policySet struct {
	Set        string           `json:"set"`
	Tier       string           `json:"tier"`
	Area       wire.Area        `json:"area"`
	Version    int              `json:"version"`
	State      string           `json:"state"`
	ProposedBy wire.Pseudonym   `json:"proposed_by"`
	ApprovedBy wire.Pseudonym   `json:"approved_by"`
	Evidence   wire.EvidenceRef `json:"evidence"`
	Disputed   string           `json:"disputed"`
}

// administrators runs the unit with Anna and Bob as policy administrators of the area sales.
func administrators(t *testing.T, kernel *trusttest.Kernel, settings map[string]string) *stage {
	t.Helper()
	made := start(t, kernel, settings)
	for _, person := range []wire.Pseudonym{anna, bob} {
		made.directory.change(person, "areas", []string{"sales"})
		made.directory.change(person, "groups", []string{"policy-admins"})
	}
	return made
}

// manage calls an operation about policy sets for somebody in the area sales, as K01 does. It returns
// the refusal of the unit, which has no code when there is none.
func (s *stage) manage(person wire.Pseudonym, id string, input client.Input, into any) problem.Problem {
	s.t.Helper()
	provider := decision.Provider(s.address)
	provider.Timeout = patience
	calls := s.Client("k01", provider, s.Issuer.Session(callctx.Token{Subject: person, Area: "sales"}))
	_, err := calls.Call(under(s.t, "operations"), id, input, into)
	if err == nil {
		return problem.Problem{}
	}
	received, answered := client.Received(err)
	if !answered {
		s.t.Fatal(err)
	}
	return *received
}

// propose lets Anna propose a set with an Idempotency-Key.
func (s *stage) propose(key string, content map[string]any) (policySet, problem.Problem) {
	s.t.Helper()
	var made policySet
	refused := s.manage(anna, "proposePolicySet", client.Input{
		Header: http.Header{"Idempotency-Key": {key}}, Body: content,
	}, &made)
	return made, refused
}

// settle passes a verdict about a version of the set sales.
func (s *stage) settle(person wire.Pseudonym, id string, version int) (policySet, problem.Problem) {
	s.t.Helper()
	var settled policySet
	refused := s.manage(person, id, client.Input{
		Path: map[string]string{"set": "sales"},
		Body: map[string]any{"version": version, "justification": "read and understood"},
	}, &settled)
	return settled, refused
}

// proposal returns a set of the area sales that passes its checks, by the names of the contract.
func proposal() map[string]any {
	entity := func(kind, id string) map[string]any {
		return map[string]any{"__entity": map[string]any{"type": "Mycelvion::" + kind, "id": id}}
	}
	return map[string]any{
		"set": "sales", "area": "sales", "disabled_defaults": []string{"default.read.source-rights-groups"},
		"policies": `@id("sales.read") @reason("test")
permit (principal, action == Mycelvion::Action::"read", resource is Mycelvion::Document)
when { principal in Mycelvion::Group::"sales-team" };`,
		"tests": []map[string]any{{
			"name": "a member of the team reads", "expected": "allow", "principal": `Person::"p-anna"`,
			"action": "read", "resource": `Document::"doc-offer"`, "context": map[string]any{
				"area": entity("Area", "sales"), "purpose": entity("Purpose", answering),
				"path": "f", "data_class": "confidential", "autonomy": "person",
			},
		}},
	}
}

// listens runs a consumer in place of K01 that passes on what it hears about policy sets.
func listens(t *testing.T, kernel *trusttest.Kernel, carrier *eventstest.Transport) <-chan events.Event {
	t.Helper()
	heard := make(chan events.Event, 10)
	_, err := unittest.Run(t, kernel.Installation, "k01", carrier.Settings(),
		func(_ context.Context, base *unit.Base) error {
			bus, err := events.Connect(base, nil)
			if err != nil {
				return err
			}
			return bus.Follow(api.Events, policies, func(_ context.Context, event events.Event) error {
				heard <- event
				return nil
			})
		})
	if err != nil {
		t.Fatal(err)
	}
	return heard
}

// proves checks the entry about a step: who took it and what the version became.
func (s *stage) proves(index int, person wire.Pseudonym, change string) {
	s.t.Helper()
	entries := s.Chain.Entries("k03.policy-set")
	if len(entries) <= index {
		s.t.Fatalf("no entry about the step to %s", change)
	}
	var fields struct {
		Change string `json:"change"`
	}
	if err := json.Unmarshal(entries[index].Fields, &fields); err != nil {
		s.t.Fatal(err)
	}
	if fields.Change != change || entries[index].Principal != person {
		s.t.Errorf("an entry about %q by %s for the step to %s", fields.Change, entries[index].Principal, change)
	}
}

// hears checks that the next event says about a step what its answer said, except for the people.
func hears(t *testing.T, heard <-chan events.Event, step policySet) {
	t.Helper()
	select {
	case event := <-heard:
		var data policySet
		if err := event.Decode(&data); err != nil {
			t.Fatal(err)
		}
		step.ProposedBy, step.ApprovedBy = "", ""
		if data != step {
			t.Errorf("heard %+v of %+v", data, step)
		}
	case <-time.After(patience):
		t.Fatalf("nobody hears of the step to %s", step.State)
	}
}

// of names a version of a set in a path.
func of(set string, version int) client.Input {
	return client.Input{Path: map[string]string{"set": set, "version": strconv.Itoa(version)}}
}
