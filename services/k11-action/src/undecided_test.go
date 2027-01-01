// Declarations that get no decision: wrong requests, neighbours that fail or answer too late, and halts. The
// attempt stays open, and nothing is left behind.

package main

import (
	"cmp"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-store/storetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
)

func TestAWrongRequestDoesNotUseTheAttempt(t *testing.T) {
	s := start(t)
	by, other := s.first(), s.first()
	person := s.permit(callctx.Token{Subject: neighbourstest.Anna}, by.run)
	cited, remembered := wire.EvidenceRef{Sequence: 1, Hash: wire.SHA256(nil)}, []wire.ID{wire.NewID()}
	noHash := map[string]any{"sequence": 1, "hash": "sha256:a"}
	for name, each := range map[string]struct {
		by      *attempt
		request client.Input
		reason  string
	}{
		"a token without a step":     {person, by.mail(lunch), "forbidden.step"},
		"another step":               {by, other.mail(lunch), "forbidden.step"},
		"another target":             {by, with(by.mail(lunch), "target", "erp:company-01"), "forbidden.step"},
		"a first attempt that cites": {by, with(by.mail(lunch), "retry_of", cited), "forbidden.step"},
		"a hash that is none":        {by, with(by.mail(lunch), "retry_of", noHash), "invalid.request"},
		"entries of the memory":      {by, with(by.mail(lunch), "memory_entries", remembered), "unavailable.not_built"},
	} {
		if _, refused := s.declare(each.by, each.request); refused != each.reason {
			t.Errorf("%s: %q instead of %q", name, refused, each.reason)
		}
	}
	bodiless := s.call(by, "declare", by.mail(`{"to":["ben@example.org"],"subject":"Lunch"}`), nil)
	if reason(bodiless) != "invalid.parameters" || !strings.Contains(bodiless.Detail, "body") {
		t.Errorf("a mail without a body: %v", bodiless)
	}
	request := by.mail(lunch)
	s.allowed(by, request)
	_, refused := s.declare(by, with(request, "parameters", jsontext.Value(abroad)))
	if refused != "conflict.idempotency" {
		t.Errorf("the same key for another mail: %q", refused)
	}
}

func TestWithoutAnAnswerNothingIsDecided(t *testing.T) {
	s := start(t)
	const tooLong = 3 * time.Second
	// lost are the reservations whose answer K11 has never got. They end by themselves.
	lost := 0
	for index, each := range []struct {
		name string
		fail func()
		// reason is what the agent learns, "halted.provider" if there is nothing else here, and origin what K11
		// has got, if anybody has answered.
		reason, origin string
		lost           int
	}{
		{name: "K02 is halted", fail: func() { s.Issuer.Fail("temporarily_unavailable") },
			origin: "k02.halted.evidence"},
		{name: "K13 is halted", fail: func() { s.Chain.Fail("halted.provider") },
			reason: "halted.evidence", origin: "k13.halted.provider"},
		{name: "K04 is halted", fail: func() { s.registry.Fail("checkAdmission", "halted.provider") },
			origin: "k04.halted.provider"},
		{name: "K04 is late", fail: func() { s.registry.Delay("checkAdmission", tooLong) }},
		{name: "K03 is halted", fail: func() { s.Rules.Fail("halted.evidence") }, origin: "k03.halted.evidence"},
		{name: "K16 is halted", fail: func() { s.budget.Fail("checkLimits", "halted.halt_state") },
			origin: "k16.halted.halt_state"},
		{name: "K16 is late", fail: func() { s.budget.Delay("checkLimits", tooLong) }, lost: 1},
		{name: "K18 is halted", fail: func() { s.Vault.Fail("halted.provider") },
			reason: "halted.keys", origin: "k18.halted.provider"},
		{name: "K19 is halted", fail: func() { s.tokens.Fail("issue", "halted.halt") }, origin: "k19.halted.halt"},
	} {
		// Each case has a tool of its own, because K11 keeps the last answer of K04 about it.
		gateway := neighbourstest.MailGateway(neighbourstest.Area)
		gateway.Version = fmt.Sprintf("1.5.%d", index)
		s.registry.Admit(gateway)
		by := s.first()
		request := with(by.mail(lunch), "tool", "mail-gateway@"+gateway.Version)
		each.fail()
		wanted := cmp.Or(each.reason, "halted.provider")
		refused := s.call(by, "declare", request, nil)
		if reason(refused) != wanted || refused.First().Code != cmp.Or(each.origin, "k11."+wanted) {
			t.Errorf("%s: %v", each.name, refused)
		}
		lost += each.lost
		if held, orders := len(s.budget.Held()), len(s.tokens.Orders()); held != index+lost || orders != index {
			t.Errorf("%s: K16 holds %d, and K19 has given %d tokens for %d mails", each.name, held, orders, index)
		}
		s.agree()
		s.allowed(by, request)
	}
}

func TestATokenThatComesTooLateIsLost(t *testing.T) {
	s := start(t)
	// With the first mail K11 has all its connections, so that the time is enough to ask K19 for the second one.
	by := s.first()
	s.allowed(by, by.mail(lunch))
	by = s.first()
	request := by.mail(lunch)
	s.tokens.Delay("issue", time.Minute)
	by.deadline = time.Now().Add(3 * time.Second)
	if _, refused := s.declare(by, request); refused != "unavailable.deadline" {
		t.Errorf("without an answer of K19: %q", refused)
	}
	s.agree()
	by.deadline = time.Time{}
	// K19 has given the token, and gives no second one for the attempt.
	if _, refused := s.declare(by, request); refused != "conflict.step_used" {
		t.Errorf("the same request afterwards: %q", refused)
	}
	s.wait("the end of its reservations", func() bool { return len(s.budget.Held()) == 1 })
}

func TestAnAttemptIsDecidedOnlyOnceAtATime(t *testing.T) {
	s := start(t)
	by := s.first()
	request := by.mail(lunch)
	s.tokens.Delay("issue", 4*time.Second)
	first := make(chan string, 1)
	go func() {
		_, refused := s.declare(by, request)
		first <- refused
	}()
	s.wait("the question to K19", func() bool { return s.tokens.Asked("issue") == 1 })
	for name, each := range map[string]client.Input{"the same request": request, "another one": by.mail(lunch)} {
		if _, refused := s.declare(by, each); refused != "conflict.declaration_state" {
			t.Errorf("%s: %q", name, refused)
		}
	}
	if refused := <-first; refused != "" {
		t.Errorf("the first request: %q", refused)
	}
	if orders := s.tokens.Orders(); len(orders) != 1 {
		t.Errorf("K19 has given %d tokens", len(orders))
	}
}

// What nobody could send gets no token, no room in the limits and no question to a person. The agent can declare
// something else in the same attempt.
func TestWhatCannotBeSentIsNotAllowed(t *testing.T) {
	s := start(t)
	for _, why := range []string{"invalid.parameters", "unavailable.not_built", "unavailable.target"} {
		for _, mail := range []string{lunch, agreement} {
			by := s.first()
			s.mail.Fail("checkTool", why)
			if _, refused := s.declare(by, by.mail(mail)); refused != why {
				t.Errorf("declared: %q instead of %q", refused, why)
			}
			if _, refused := s.try("k07", nil, preview(mail)); refused != why {
				t.Errorf("tried: %q instead of %q", refused, why)
			}
			if held := s.budget.Held(); len(held) != 0 {
				t.Errorf("%s, and K16 holds %v", why, held)
			}
			s.mail.Fail("checkTool", "")
			made := s.allowed(by, by.mail(lunch))
			if _, refused := s.about(by, "withdrawDeclaration", made.ID); refused != "" {
				t.Errorf("withdrawn: %q", refused)
			}
		}
	}
	if sent := s.mail.Sent(); len(sent) != 0 {
		t.Errorf("the adapter has got %+v", sent)
	}
	if asked := s.fields("h.decision", "result"); slices.Contains(asked, any("refer")) {
		t.Error("a person is asked about what nobody can send")
	}
}

func TestAHaltStopsDeclarations(t *testing.T) {
	s := start(t)
	for _, each := range []halt.Halt{
		{Scope: halt.ActionType, Target: "mail.send"}, {Scope: halt.Tool, Target: "mail-gateway"},
		{Scope: halt.Agent, Target: string(neighbourstest.Clerk)},
		{Scope: halt.Installation, State: halt.Observation},
	} {
		name := fmt.Sprintf("a halt of %s %s", each.Scope, each.Target)
		answers := func(wanted string) func() bool {
			return func() bool {
				by := s.first()
				_, refused := s.declare(by, by.mail(lunch))
				return refused == wanted
			}
		}
		s.Halts.Set(each)
		s.wait(name, answers("halted.halt"))
		before := len(s.Chain.Entries("h.declaration"))
		if !answers("halted.halt")() || len(s.Chain.Entries("h.declaration")) != before {
			t.Errorf("%s, and something is declared", name)
		}
		s.Halts.Set()
		s.wait("the end of "+name, answers(""))
	}
}

func TestWithoutTheDatabaseNothingIsDeclared(t *testing.T) {
	s := start(t)
	by := s.first()
	request := by.mail(lunch)
	storetest.Outage(t, func() {
		if _, refused := s.declare(by, request); refused != "unavailable.provider" {
			t.Errorf("%q", refused)
		}
	})
	if declared := s.Chain.Entries("h.declaration"); len(declared) != 0 {
		t.Errorf("%d declarations that nobody knows", len(declared))
	}
	s.wait("the end of the outage", func() bool {
		_, refused := s.declare(by, request)
		return refused == ""
	})
}
