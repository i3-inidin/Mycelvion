package proofs_test

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/neighbourstest"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/proofs"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/rulebook"
)

// stage is the evidence chain with K11 before it.
type stage struct {
	t      *testing.T
	chain  *trusttest.Chain
	proofs *proofs.Proofs
	ctx    context.Context
	about  declaration.Declaration
}

// open starts the chain for a mail that an agent has declared.
func open(t *testing.T) *stage {
	t.Helper()
	kernel, token := trusttest.New(t), neighbourstest.StepToken(1)
	calls := kernel.Client("k11", evidence.Provider(kernel.Chain.Address), kernel.Issuer.Session(token))
	return &stage{
		t: t, chain: kernel.Chain, ctx: neighbourstest.Within(t, token),
		proofs: proofs.New(evidence.NewWriter("k11", calls, servicetest.Catalogue(t, "k11"))),
		about: declaration.Declaration{
			ID: wire.NewID(), Attempt: declaration.Attempt{Plan: token.Step.Plan, Step: 1, Number: 1},
			StepToken: token.ID, Round: 1, Delegation: token.Delegation, Action: "mail.send",
			Tool: "mail-gateway@1.4.0", Target: neighbourstest.Mailbox, Params: wire.SHA256([]byte("a mail")),
		},
	}
}

// fields returns those of the only entry of a type, and checks who is behind it.
func (s *stage) fields(kind string) map[string]any {
	s.t.Helper()
	entry := s.chain.Only(s.t, kind)
	if entry.Principal != neighbourstest.Anna || entry.Actor != neighbourstest.Clerk ||
		entry.Purpose != neighbourstest.Purpose {
		s.t.Errorf("%s by %s for %s with the purpose %s", kind, entry.Actor, entry.Principal, entry.Purpose)
	}
	var found map[string]any
	if err := json.Unmarshal(entry.Fields, &found); err != nil {
		s.t.Fatal(err)
	}
	return found
}

// expect compares fields with those that a test wants, and no others may be there.
func (s *stage) expect(kind string, wanted map[string]any) {
	s.t.Helper()
	found := s.fields(kind)
	for name, value := range wanted {
		if fmt.Sprint(found[name]) != fmt.Sprint(value) {
			s.t.Errorf("%s: %s is %v instead of %v", kind, name, found[name], value)
		}
	}
	if len(found) != len(wanted) {
		s.t.Errorf("%s has the fields %v instead of %v", kind, found, wanted)
	}
}

func TestDeclared(t *testing.T) {
	s := open(t)
	// A declaration that is decided again is still the same one.
	for range 2 {
		if err := s.proofs.Declared(s.ctx, s.about); err != nil {
			t.Fatal(err)
		}
	}
	s.expect("h.declaration", map[string]any{
		"declaration": s.about.ID, "action": "mail.send", "tool": "mail-gateway:1.4.0",
		"target": neighbourstest.Mailbox, "params_hash": s.about.Params, "delegation": s.about.Delegation,
		"plan": s.about.Attempt.Plan, "step": 1, "attempt": 1,
	})
}

func TestAnUnknownActionHasNoParameters(t *testing.T) {
	s := open(t)
	s.about.Params = ""
	if err := s.proofs.Declared(s.ctx, s.about); err != nil {
		t.Fatal(err)
	}
	if hash, there := s.fields("h.declaration")["params_hash"]; there {
		t.Errorf("hash %v", hash)
	}
}

func TestAnAllowedDeclarationKeepsItsAttempt(t *testing.T) {
	s := open(t)
	s.about.Decision = declaration.Decision{
		Result: rulebook.Allow, Rulebook: "0123456789abcdef", Facts: wire.SHA256([]byte("facts")),
		Access: wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte("k03"))},
		Limits: wire.EvidenceRef{Sequence: 8, Hash: wire.SHA256([]byte("k16"))},
	}
	decided, step, err := s.proofs.Decided(s.ctx, s.about)
	if err != nil || decided == (wire.EvidenceRef{}) || step != (wire.EvidenceRef{}) {
		t.Errorf("%v, %v, %v", decided, step, err)
	}
	s.expect("h.decision", map[string]any{
		"declaration": s.about.ID, "result": "allow", "rulebook_version": "0123456789abcdef",
		"facts_hash": s.about.Decision.Facts,
		"access":     "7@" + string(wire.SHA256([]byte("k03"))), "limits": "8@" + string(wire.SHA256([]byte("k16"))),
	})
	if len(s.chain.Entries("t.step")) != 0 {
		t.Error("the attempt has ended")
	}
}

func TestADenialEndsTheAttempt(t *testing.T) {
	s := open(t)
	s.about.Decision = declaration.Decision{
		Result: rulebook.Deny, Step: declaration.StepValidation, Reason: declaration.ToolNotAdmitted,
	}
	decided, step, err := s.proofs.Decided(s.ctx, s.about)
	if err != nil || decided == step || step == (wire.EvidenceRef{}) {
		t.Errorf("%v, %v, %v", decided, step, err)
	}
	s.expect("h.decision", map[string]any{
		"declaration": s.about.ID, "result": "deny", "step": "validation", "reason": "tool_not_admitted",
	})
	s.expect("t.step", map[string]any{
		"plan": s.about.Attempt.Plan, "step": 1, "attempt": 1, "jti": s.about.StepToken,
		"result": "refused", "reason": "not_executed",
	})
}

func TestAReferralSaysWhichRulesAsk(t *testing.T) {
	s := open(t)
	s.about.Decision = declaration.Decision{
		Result: rulebook.Refer, Step: declaration.StepRules, Referral: wire.NewID(), Rulebook: "0123456789abcdef",
		Rules: []string{"default.payment.second-person@1"},
	}
	if _, step, err := s.proofs.Decided(s.ctx, s.about); err != nil || step != (wire.EvidenceRef{}) {
		t.Errorf("%v, %v", step, err)
	}
	s.expect("h.decision", map[string]any{
		"declaration": s.about.ID, "result": "refer", "step": "rulebook", "referral": s.about.Decision.Referral,
		"rules": []string{"default.payment.second-person@1"}, "rulebook_version": "0123456789abcdef",
	})
}

func TestWithoutTheChainNothingIsProven(t *testing.T) {
	s := open(t)
	s.chain.Fail("halted.provider")
	s.about.Decision = declaration.Decision{Result: rulebook.Deny, Step: declaration.StepAccess}
	for name, err := range map[string]error{
		"declared": s.proofs.Declared(s.ctx, s.about),
		"decided":  func() error { _, _, err := s.proofs.Decided(s.ctx, s.about); return err }(),
	} {
		if failure, known := problem.As(err); !known || failure.Code != "k11.halted.evidence" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if entries := s.chain.Entries(""); len(entries) != 0 {
		t.Errorf("%d entries", len(entries))
	}
}
