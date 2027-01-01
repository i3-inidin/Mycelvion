// Actions that are carried out: what the tool gets, what becomes of it, and what stands in the evidence chain.

package main

import (
	"encoding/json/jsontext"
	"net/http"
	"reflect"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
)

// carried is what somebody learns about an execution.
type carried struct {
	ID          wire.ID            `json:"id"`
	Declaration wire.ID            `json:"declaration"`
	State       string             `json:"state"`
	Action      string             `json:"action"`
	Tool        string             `json:"tool"`
	Target      string             `json:"target"`
	Parameters  jsontext.Value     `json:"parameters"`
	Guarantee   string             `json:"guarantee"`
	ResolvedBy  string             `json:"resolved_by"`
	BlockReason string             `json:"block_reason"`
	Receipt     *jose.SignatureSet `json:"receipt"`
	Reference   string             `json:"target_ref"`
	Evidence    wire.EvidenceRef   `json:"evidence"`
}

// sending returns the request to carry out what was declared, with a key of its own.
func sending(declared told, parameters string) client.Input {
	return client.Input{
		Header: http.Header{
			"Idempotency-Key": {string(wire.NewID())}, "Mycelvion-Action-Token": {declared.Token},
		},
		Body: map[string]any{"declaration": declared.ID, "parameters": jsontext.Value(parameters)},
	}
}

// execute sends such a request and returns the answer, or the reason why there is none.
func (s *stage) execute(by *attempt, request client.Input) (carried, string) {
	s.t.Helper()
	var answer carried
	refused := s.call(by, "execute", request, &answer)
	return answer, reason(refused)
}

// look asks for an execution through a component.
func (s *stage) look(component string, by *attempt, execution wire.ID) (carried, string) {
	s.t.Helper()
	var answer carried
	input := client.Input{Path: map[string]string{"execution": string(execution)}}
	refused := s.callFrom(component, by, "getExecution", input, &answer)
	return answer, reason(refused)
}

// last returns what K19 thinks of the newest token.
func (s *stage) last() neighbourstest.Order {
	s.t.Helper()
	orders := s.tokens.Orders()
	return orders[len(orders)-1]
}

func TestAnActionIsSentOnceAndProven(t *testing.T) {
	s := start(t)
	by := s.first()
	declared := s.allowed(by, by.mail(lunch))
	s.mail.Say(map[string]any{"state": "done", "target_ref": "<1@example.org>", "status": "250"})
	request := sending(declared, lunch)
	made, refused := s.execute(by, request)
	wanted := carried{
		ID: made.ID, Declaration: declared.ID, State: "done", Action: "mail.send", Tool: "mail-gateway@1.4.0",
		Target: neighbourstest.Mailbox, Guarantee: "verifiable", Receipt: made.Receipt, Reference: "<1@example.org>",
		Evidence: made.Evidence,
	}
	if refused != "" || !reflect.DeepEqual(made, wanted) || made.Evidence == none || made.Receipt == nil {
		t.Fatalf("%q, %+v", refused, made)
	}
	if again, refused := s.execute(by, request); refused != "" || !reflect.DeepEqual(again, made) {
		t.Errorf("the same request gets %q, %+v", refused, again)
	}
	if _, refused := s.execute(by, sending(declared, lunch)); refused != "conflict.declaration_state" {
		t.Errorf("another request with the same token: %q", refused)
	}
	sent, token := s.mail.Sent(), s.last()
	if len(sent) != 1 || token.State != "consumed" {
		t.Fatalf("the adapter has got %+v, and the token %s is %s", sent, token.Token, token.State)
	}
	// A tool that checks neither token nor receipt does not learn about whom they are.
	got := sent[0]
	if got.Execution != made.ID || got.Correlation != token.Token || got.Token != "" || got.Receipt != "" {
		t.Errorf("the adapter has got %+v", got)
	}
}

// Whoever has lost the answer finds the execution through the declaration.
func TestAnExecutionIsFoundThroughItsDeclaration(t *testing.T) {
	s := start(t)
	by := s.first()
	declared := s.allowed(by, by.mail(lunch))
	made, refused := s.execute(by, sending(declared, lunch))
	found, _ := s.about(by, "getDeclaration", declared.ID)
	if refused != "" || found.State != "executed" || found.Execution != made.ID || found.StepEvidence == none {
		t.Errorf("%q, and the declaration is %+v", refused, found)
	}
	if again, refused := s.look("k06-proxy", by, found.Execution); refused != "" || !reflect.DeepEqual(again, made) {
		t.Errorf("%q, %+v instead of %+v", refused, again, made)
	}
}

func TestEveryOutcomeSaysWhatIsKnown(t *testing.T) {
	s := start(t)
	var states, results, reasons []any
	counted := 0
	for _, each := range []struct {
		name          string
		happens       func()
		state, reason string
		counts        bool
	}{
		{"the tool has done it", func() {}, "done", "", true},
		{"the tool refuses it", func() { s.mail.Say(map[string]any{"state": "failed", "status": "550"}) },
			"failed", "target_error", false},
		{"the answer was lost", func() { s.mail.Say(map[string]any{"state": "unresolved"}) },
			"unresolved", "timeout", true},
		{"a block without a guardian", func() { s.mail.Say(map[string]any{"state": "blocked"}) },
			"unresolved", "timeout", true},
		{"the adapter has sent nothing", func() { s.mail.Fail("performAction", "unavailable.target") },
			"failed", "not_executed", false},
		{"the adapter has failed", func() { s.mail.Fail("performAction", "internal.unexpected") },
			"unresolved", "timeout", true},
		{"the adapter is halted", func() { s.mail.Fail("performAction", "halted.halt") }, "failed", "halted", false},
		{"K19 refuses the use", func() { s.tokens.Fail("consume", "halted.halt") }, "failed", "not_executed", false},
	} {
		by := s.first()
		declared := s.allowed(by, by.mail(lunch))
		each.happens()
		made, refused := s.execute(by, sending(declared, lunch))
		s.agree()
		if refused != "" || made.State != each.state || made.Evidence == none {
			t.Errorf("%s: %q, %+v", each.name, refused, made)
		}
		if (made.Receipt == nil) != (each.reason == "not_executed" || each.reason == "halted") {
			t.Errorf("%s, and the receipt is %v", each.name, made.Receipt)
		}
		if state := s.last().State; state == "reserved" {
			t.Errorf("%s, and the token can still be used", each.name)
		}
		if each.counts {
			counted++
		}
		var reason any
		if each.reason != "" {
			reason = each.reason
		}
		states, results, reasons = append(states, each.state), append(results, each.state), append(reasons, reason)
	}
	if said := s.fields("h.execution", "state"); !slices.Equal(said, states) {
		t.Errorf("h.execution says %q instead of %q", said, states)
	}
	if said := s.fields("t.step", "result"); !slices.Equal(said, results) {
		t.Errorf("t.step says %q instead of %q", said, results)
	}
	if said := s.fields("t.step", "reason"); !slices.Equal(said, reasons) {
		t.Errorf("t.step gives the reasons %q instead of %q", said, reasons)
	}
	s.wait("K16 knows what counts", func() bool {
		return len(s.budget.Counted()) == counted && len(s.budget.Held()) == 0
	})
	s.events("k11.execution.done", "execution", 5)
	s.events("k11.execution.unresolved", "execution", 3)
}

func TestARequestThatDoesNotFitUsesNothingUp(t *testing.T) {
	s := start(t)
	by, other := s.first(), s.first()
	declared, others := s.allowed(by, by.mail(lunch)), s.allowed(other, other.mail(lunch))
	janitor := by.claims
	janitor.Actor = &callctx.Actor{Subject: "a-01h2xcejqtf2nbrexx3vqjhp59", Runtime: wire.NewID()}
	person := s.permit(callctx.Token{Subject: neighbourstest.Anna}, by.run)
	foreign, forged := declared, declared
	foreign.Token, forged.Token = others.Token, by.text
	for name, each := range map[string]struct {
		by      *attempt
		request client.Input
		reason  string
	}{
		"the token of another action": {by, sending(foreign, lunch), "forbidden.action_token"},
		"something K19 has not given": {by, sending(forged, lunch), "forbidden.action_token"},
		"other parameters":            {by, sending(declared, abroad), "forbidden.action_token"},
		"parameters of no mail":       {by, sending(declared, `{}`), "forbidden.action_token"},
		"another step":                {other, sending(declared, lunch), "forbidden.step"},
		"another agent":               {s.permit(janitor, by.run), sending(declared, lunch), "invalid.not_found"},
		"a person without a step":     {person, sending(declared, lunch), "forbidden.step"},
	} {
		if _, refused := s.execute(each.by, each.request); refused != each.reason {
			t.Errorf("%s: %q instead of %q", name, refused, each.reason)
		}
	}
	if sent := s.mail.Sent(); len(sent) != 0 || len(s.Chain.Entries("h.execution")) != 0 {
		t.Errorf("the adapter has got %+v", sent)
	}
	if made, refused := s.execute(by, sending(declared, lunch)); refused != "" || made.State != "done" {
		t.Errorf("the right request afterwards: %q, %+v", refused, made)
	}
}

func TestWhoeverCannotAnswerBeforeCostsNothing(t *testing.T) {
	s := start(t)
	for _, each := range []struct {
		name   string
		fail   func()
		reason string
	}{
		{"the tool is down", func() { s.mail.Fail("checkTool", "unavailable.target") }, "unavailable.target"},
		{"no adapter can send it", func() { s.mail.Fail("checkTool", "unavailable.not_built") },
			"unavailable.not_built"},
		{"no request can hold it", func() { s.mail.Fail("checkTool", "invalid.parameters") }, "invalid.parameters"},
		{"K18 signs no receipt", func() { s.Vault.Fail("halted.provider") }, "halted.keys"},
	} {
		by := s.first()
		declared := s.allowed(by, by.mail(lunch))
		request, before := sending(declared, lunch), len(s.mail.Sent())
		each.fail()
		_, refused := s.execute(by, request)
		if state := s.last().State; refused != each.reason || state != "reserved" || len(s.mail.Sent()) != before {
			t.Errorf("%s: %q, and the token is %s", each.name, refused, state)
		}
		s.agree()
		if made, refused := s.execute(by, request); refused != "" || made.State != "done" {
			t.Errorf("%s, and afterwards: %q, %+v", each.name, refused, made)
		}
	}
}

func TestAHaltStopsWhatWasAllowed(t *testing.T) {
	s := start(t)
	by := s.first()
	request := sending(s.allowed(by, by.mail(lunch)), lunch)
	s.Halts.Set(halt.Halt{Scope: halt.ActionType, Target: "mail.send"})
	// The unit hears of the halt a moment later. Until then others ask, who send nothing.
	s.wait("the halt", func() bool {
		another := s.first()
		_, refused := s.declare(another, another.mail(lunch))
		return refused == "halted.halt"
	})
	if _, refused := s.execute(by, request); refused != "halted.halt" || len(s.mail.Sent()) != 0 {
		t.Errorf("%q, and the adapter has got %d actions", refused, len(s.mail.Sent()))
	}
	s.Halts.Set()
	s.wait("the end of the halt", func() bool {
		made, _ := s.execute(by, request)
		return made.State == "done"
	})
	if sent := s.mail.Sent(); len(sent) != 1 {
		t.Errorf("the adapter has got %d actions", len(sent))
	}
}
