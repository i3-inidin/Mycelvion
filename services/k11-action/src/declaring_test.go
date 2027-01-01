// Declarations that get a decision, and what they leave with the neighbours and in the evidence chain.

package main

import (
	"cmp"
	"encoding/json/v2"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
)

// none is no entry of the evidence chain.
var none wire.EvidenceRef

// fields returns what the entries of a type say about one of their fields.
func (s *stage) fields(kind, name string) []any {
	s.t.Helper()
	var found []any
	for _, entry := range s.Chain.Entries(kind) {
		var said map[string]any
		if err := json.Unmarshal(entry.Fields, &said); err != nil {
			s.t.Fatal(err)
		}
		found = append(found, said[name])
	}
	return found
}

// events waits for the events of a type and returns what they say about one of their members.
func (s *stage) events(kind, name string, count int) []any {
	s.t.Helper()
	s.wait(kind, func() bool { return len(s.heard.of(s.t, kind)) >= count })
	var found []any
	for _, each := range s.heard.of(s.t, kind) {
		found = append(found, each[name])
	}
	return found
}

func TestAnAgentGetsATokenForItsMail(t *testing.T) {
	s := start(t)
	by := s.first()
	request := by.mail(lunch)
	made := s.allowed(by, request)
	if left := time.Until(made.TokenExpires.Time); left < time.Minute || left > 3*time.Minute {
		t.Errorf("the token lasts %s", left)
	}
	if again := s.allowed(by, request); again != made {
		t.Errorf("the same request gets %+v instead of %+v", again, made)
	}
	// Only the answer to the request itself has the token.
	made.Token = ""
	if found, refused := s.about(by, "getDeclaration", made.ID); refused != "" || found != made {
		t.Errorf("%q, %+v instead of %+v", refused, found, made)
	}
	if _, refused := s.declare(by, by.mail(lunch)); refused != "conflict.step_used" {
		t.Errorf("another declaration of the attempt: %q", refused)
	}
}

func TestWhatADeclarationLeavesWithTheOthers(t *testing.T) {
	s := start(t)
	by := s.first()
	request := by.mail(lunch)
	request.Header.Set(decision.SessionHeader, "ui=1; sd=0; ee=0")
	made := s.allowed(by, request)
	order := s.tokens.Orders()[0]
	if order.Decided.Declaration != made.ID || order.Runtime != by.key.Public().Thumbprint() {
		t.Errorf("K19 has got %+v", order)
	}
	if held := s.budget.Held(); !slices.Equal(held, []wire.ID{order.Decided.Reservation}) {
		t.Errorf("K16 holds %s, and K19 was told %s", held, order.Decided.Reservation)
	}
	asked := s.Rules.Asked()
	marks := asked[len(asked)-1].Session
	if marks == nil || *marks != (decision.Session{UntrustedInput: true}) {
		t.Errorf("K03 was told %+v about the session", marks)
	}
	for _, kind := range []string{"h.declaration", "h.decision"} {
		entry := s.Chain.Only(t, kind)
		if entry.Principal != neighbourstest.Anna || entry.Actor != neighbourstest.Clerk || entry.Run != by.run {
			t.Errorf("%s names %s, %s and the run %s", kind, entry.Principal, entry.Actor, entry.Run)
		}
	}
}

func TestWhoeverSaysNoEndsTheAttempt(t *testing.T) {
	s := start(t)
	var steps, results []any
	for _, each := range []struct {
		step       string
		refuse     func()
		tool, mail string
	}{
		{step: "validation", refuse: func() {}, tool: "mail-gateway@9.0.0"},
		{step: "k03", refuse: func() { s.Rules.Allow(nil) }},
		{step: "k16", refuse: func() { s.budget.Exhaust("mail.per-agent-day") }},
		{step: "rulebook", refuse: func() {}, mail: abroad},
	} {
		by := s.first()
		each.refuse()
		made, refused := s.declare(by,
			with(by.mail(cmp.Or(each.mail, lunch)), "tool", cmp.Or(each.tool, "mail-gateway@1.4.0")))
		s.agree()
		// The answer is the same whoever said no.
		wanted := told{
			ID: made.ID, State: "denied", Result: "deny", Evidence: made.Evidence, StepEvidence: made.StepEvidence,
		}
		if refused != "" || made != wanted || made.Evidence == none || made.StepEvidence == none {
			t.Errorf("%s: %q, %+v", each.step, refused, made)
		}
		if _, refused := s.declare(by, by.mail(lunch)); refused != "conflict.step_used" {
			t.Errorf("%s, and another declaration of the attempt: %q", each.step, refused)
		}
		steps, results = append(steps, each.step), append(results, "refused")
	}
	if held, orders := s.budget.Held(), s.tokens.Orders(); len(held) != 0 || len(orders) != 0 {
		t.Errorf("K16 holds %s, and K19 has given %d tokens", held, len(orders))
	}
	if said := s.fields("h.decision", "step"); !slices.Equal(said, steps) {
		t.Errorf("the steps %q instead of %q", said, steps)
	}
	if said := s.fields("t.step", "result"); !slices.Equal(said, results) {
		t.Errorf("the attempts have ended with %q", said)
	}
	// Only what the rules say about an agent is an event.
	agents := s.events("k11.content.rejected", "agent", 1)
	if !slices.Equal(agents, []any{string(neighbourstest.Clerk)}) {
		t.Errorf("events about %q", agents)
	}
}

// No adapter learns yet for whom an action is, so nobody gets a token for a target of their own.
func TestAnOwnTargetGetsNoToken(t *testing.T) {
	s := start(t)
	claims := neighbourstest.StepToken(1)
	claims.Step.Target = neighbourstest.OwnMailbox
	by := s.permit(claims, wire.NewID())
	made, refused := s.declare(by, with(by.mail(lunch), "target", neighbourstest.OwnMailbox))
	if refused != "" || made.State != "denied" || made.Token != "" {
		t.Errorf("%q, %+v", refused, made)
	}
	if why := s.fields("h.decision", "reason"); !slices.Equal(why, []any{"owner_unknown"}) {
		t.Errorf("the reasons are %q", why)
	}
	if held, orders := s.budget.Held(), s.tokens.Orders(); len(held) != 0 || len(orders) != 0 {
		t.Errorf("K16 holds %s, and K19 has given %d tokens", held, len(orders))
	}
}

func TestARuleCanAskForAPerson(t *testing.T) {
	s := start(t)
	by := s.first()
	made, refused := s.declare(by, by.mail(agreement))
	wanted := told{ID: made.ID, State: "referred", Result: "refer", Referral: made.Referral, Evidence: made.Evidence}
	if refused != "" || made != wanted || made.Referral == "" {
		t.Fatalf("%q, %+v", refused, made)
	}
	if again, _ := s.declare(by, by.mail(agreement)); again.Referral != made.Referral || again.State != "referred" {
		t.Errorf("the same mail once more: %+v", again)
	}
	if held, orders := s.budget.Held(), s.tokens.Orders(); len(held) != 0 || len(orders) != 0 {
		t.Errorf("K16 holds %s, and K19 has given %d tokens", held, len(orders))
	}
	if states := s.events("k11.referral.changed", "state", 1); !slices.Equal(states, []any{"pending"}) {
		t.Errorf("events with %q", states)
	}
	// A person confirms it, which is not built yet. The agent declares again, and everybody is asked again.
	s.change("UPDATE referral SET state = 'confirmed', expires = $2 WHERE id = $1",
		string(made.Referral), time.Now().Add(time.Minute))
	s.allowed(by, by.mail(agreement))
	if approval := s.tokens.Orders()[0].Decided.Approval; approval != made.Referral {
		t.Errorf("the token rests on the approval %q instead of %s", approval, made.Referral)
	}
	if access, limits := len(s.Rules.Asked()), len(s.budget.Checks()); access != 3 || limits != 3 {
		t.Errorf("K03 was asked %d times and K16 %d times about three declarations", access, limits)
	}
	// A confirmation is for one token.
	other := s.first()
	if next, _ := s.declare(other, other.mail(agreement)); next.State != "referred" || next.Referral == made.Referral {
		t.Errorf("the same mail in another plan: %+v", next)
	}
}

func TestASecondAttemptCitesTheEndOfTheFirst(t *testing.T) {
	s := start(t)
	first := s.first()
	made := s.allowed(first, first.mail(lunch))
	second := s.second(first)
	_, refused := s.declare(second, with(second.mail(lunch), "retry_of", made.Evidence))
	if refused != "forbidden.step" {
		t.Errorf("a second attempt while the first can be used: %q", refused)
	}
	// The step token ends, and nothing was executed.
	s.change("UPDATE attempt SET expires = now() - interval '1 second' WHERE plan = $1",
		string(first.claims.Step.Plan))
	var ended told
	s.wait("the end of the first attempt", func() bool {
		ended, _ = s.about(first, "getDeclaration", made.ID)
		return ended.StepEvidence != none
	})
	if said := s.fields("t.step", "reason"); !slices.Equal(said, []any{"token_expired"}) {
		t.Errorf("the attempts have ended with %q", said)
	}
	s.allowed(second, with(second.mail(lunch), "retry_of", ended.StepEvidence))
	order := s.tokens.Orders()[1]
	if order.RetryOf == nil || *order.RetryOf != ended.StepEvidence || order.Decided.Step.Attempt != 2 {
		t.Errorf("K19 has got %+v", order)
	}
}
