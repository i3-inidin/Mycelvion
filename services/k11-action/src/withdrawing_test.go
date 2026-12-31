// Declarations that somebody takes back.

package main

import (
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
)

func TestADeclarationCanBeTakenBack(t *testing.T) {
	s := start(t)
	by := s.first()
	made := s.allowed(by, by.mail(lunch))
	s.tokens.Fail("revoke", "halted.provider")
	if _, refused := s.about(by, "withdrawDeclaration", made.ID); refused != "halted.provider" {
		t.Errorf("while K19 is halted: %q", refused)
	}
	if found, _ := s.about(by, "getDeclaration", made.ID); found.State != "allowed" {
		t.Errorf("the token can still be used, and the declaration is %s", found.State)
	}
	s.agree()
	for range 2 {
		if _, refused := s.about(by, "withdrawDeclaration", made.ID); refused != "" {
			t.Errorf("%q", refused)
		}
	}
	if found, _ := s.about(by, "getDeclaration", made.ID); found.State != "withdrawn" {
		t.Errorf("the declaration is %s", found.State)
	}
	if state, held := s.tokens.Orders()[0].State, s.budget.Held(); state != "invalid" || len(held) != 0 {
		t.Errorf("the token is %s, and K16 holds %s", state, held)
	}
}

func TestWhatCannotBeTakenBack(t *testing.T) {
	s := start(t)
	by, denied := s.first(), s.first()
	used := s.allowed(by, by.mail(lunch))
	s.tokens.Use(s.tokens.Orders()[0].Token)
	refusal, _ := s.declare(denied, denied.mail(abroad))
	ben, janitor := s.first().claims, s.first().claims
	ben.Subject = "p-01h2xcejqtf2nbrexx3vqjhp49"
	janitor.Actor.Subject = "a-01h2xcejqtf2nbrexx3vqjhp59"
	for name, each := range map[string]struct {
		by          *attempt
		declaration wire.ID
		reason      string
	}{
		"one whose token was used": {by, used.ID, "conflict.declaration_state"},
		"a denied one":             {denied, refusal.ID, "conflict.declaration_state"},
		"one that nobody knows":    {by, wire.NewID(), "invalid.not_found"},
		"that of another person":   {s.permit(ben, by.run), used.ID, "invalid.not_found"},
		"that of another agent":    {s.permit(janitor, by.run), used.ID, "invalid.not_found"},
	} {
		if _, refused := s.about(each.by, "withdrawDeclaration", each.declaration); refused != each.reason {
			t.Errorf("%s: %q instead of %q", name, refused, each.reason)
		}
	}
}

func TestAReferralEndsWithItsLastDeclaration(t *testing.T) {
	s := start(t)
	by := s.first()
	first, _ := s.declare(by, by.mail(agreement))
	second, _ := s.declare(by, by.mail(agreement))
	for _, each := range []told{first, second} {
		if _, refused := s.about(by, "withdrawDeclaration", each.ID); refused != "" {
			t.Fatalf("%+v: %q", each, refused)
		}
	}
	if states := s.events("k11.referral.changed", "state", 2); !slices.Equal(states, []any{"pending", "expired"}) {
		t.Errorf("events with %q", states)
	}
	s.wait("the entry", func() bool { return len(s.Chain.Entries("h.approval")) > 0 })
	entry := s.Chain.Only(t, "h.approval")
	if entry.Principal != "" || entry.Purpose != neighbourstest.Purpose || entry.Run != by.run {
		t.Errorf("%+v", entry)
	}
	// The attempt goes on.
	s.allowed(by, by.mail(lunch))
}
