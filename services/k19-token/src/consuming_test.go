package main

import (
	"fmt"
	"slices"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
)

var (
	// payment is what every token is issued for.
	payment = wire.SHA256([]byte("payment"))
	other   = wire.SHA256([]byte("another payment"))
)

// consume uses a token as K11 does right before it executes. It returns the code of a refusal.
func (s *stage) consume(id wire.ID, parameters wire.Hash) string {
	s.t.Helper()
	input := about(id, "")
	input.Body = map[string]wire.Hash{"params": parameters}
	return s.call("k11", "consume", input, nil)
}

// expectUse checks how K19 answers to a use.
func (s *stage) expectUse(what string, id wire.ID, parameters wire.Hash, wanted string) {
	s.t.Helper()
	if got := s.consume(id, parameters); got != wanted {
		s.t.Errorf("%s: %q instead of %q", what, got, wanted)
	}
}

func TestK11UsesATokenOnce(t *testing.T) {
	made := start(t)
	made.agree()
	step, unknown := agentStep(1), wire.NewID()
	issued, refused := made.issue(step, "a payment", made.decide(step, nil))
	if refused != "" {
		t.Fatal(refused)
	}
	made.expectUse("another payment", issued.ID, other, "conflict.mismatch")
	made.expectState(issued.ID, ledger.Reserved, "")
	made.expectUse("the payment", issued.ID, payment, "")
	made.expectState(issued.ID, ledger.Consumed, "")
	made.expectUse("the payment again", issued.ID, payment, "conflict.token_state")
	made.expectUse("a token nobody knows", unknown, payment, "conflict.token_state")
	if refused := made.call("k11", "revoke", about(issued.ID, "withdrawn"), nil); refused != "" {
		t.Errorf("the end of a declaration: %q", refused)
	}
	made.expectState(issued.ID, ledger.Consumed, "")

	var wanted []string
	for _, each := range [][2]string{
		{string(issued.ID), "mismatch"}, {string(issued.ID), "consumed"}, {string(issued.ID), "invalid"},
		{string(unknown), "invalid"},
	} {
		wanted = append(wanted, fmt.Sprintf(`{"jti":"%s","result":"%s"}`, each[0], each[1]))
	}
	if proof := made.entries("h.token.consumed", len(wanted)); !slices.Equal(proof, wanted) {
		t.Errorf("proof %q instead of %q", proof, wanted)
	}
}

func TestNothingIsExecutedWithoutTheProofOfAUse(t *testing.T) {
	made := start(t)
	token := made.issued("finance")
	made.Chain.Fail("halted.provider")
	made.expectUse("without K13", token.Claims.ID, payment, "halted.evidence")
	made.expectState(token.Claims.ID, ledger.Consumed, "")
	made.Chain.Fail("")
	wanted := fmt.Sprintf(`{"jti":"%s","result":"consumed"}`, token.Claims.ID)
	if proof := made.entries("h.token.consumed", 1); !slices.Equal(proof, []string{wanted}) {
		t.Errorf("proof %q instead of %s", proof, wanted)
	}
	made.expectUse("with K13 again", token.Claims.ID, payment, "conflict.token_state")
}

func TestAHaltStopsTheUseOfATokenThatIsThere(t *testing.T) {
	made := start(t)
	token := made.issued("finance")
	// A use for another payment changes nothing, so it shows when a halt is there and when it is over.
	answers := func(wanted string) func() bool {
		return func() bool { return made.consume(token.Claims.ID, other) == wanted }
	}
	for _, each := range []halt.Halt{
		{Scope: halt.Area, Target: "finance"}, {Scope: halt.Tool, Target: "erp-payments"},
		{Scope: halt.ActionType, Target: "payment.create"}, {Scope: halt.Task, Target: string(token.Run)},
		{Scope: halt.Token, Target: string(token.Claims.ID)}, {Scope: halt.Key, Target: token.Key},
		{Scope: halt.Installation, State: halt.Observation},
	} {
		name := fmt.Sprintf("a halt of %s %s", each.Scope, each.Target)
		made.Halts.Set(each)
		made.wait(name, answers("halted.halt"))
		made.Halts.Set()
		made.wait("the end of "+name, answers("conflict.mismatch"))
	}
	made.expectUse("after all halts", token.Claims.ID, payment, "")
}

func TestARevokedTokenCannotBeUsed(t *testing.T) {
	made := start(t)
	token := made.issued("finance")
	if refused := made.call("k14", "revokeBulk", orderBulk("area", "finance"), nil); refused != "" {
		t.Fatal(refused)
	}
	made.expectUse("a revoked token", token.Claims.ID, payment, "conflict.token_state")
	var list struct {
		Revoked []wire.ID `json:"revoked"`
	}
	refused := made.call("k20", "listRevocations", client.Input{}, &list)
	if refused != "" || !slices.Equal(list.Revoked, []wire.ID{token.Claims.ID}) {
		t.Errorf("verifiers hear of %v, %q", list.Revoked, refused)
	}
}
