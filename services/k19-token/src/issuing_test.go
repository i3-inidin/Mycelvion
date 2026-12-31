package main

import (
	"fmt"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/decisions"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/tokens"
)

// agree lets everybody agree to payments.
func (s *stage) agree() {
	s.Rules.Allow(func(asked trusttest.Asked) bool {
		return asked.Caller == "k19" && asked.Acting == helper && asked.Action == "payment.create"
	})
	s.Rules.Fail("")
	s.budget.set("open", time.Hour, "")
	s.Issuer.Fail("")
	s.Chain.Fail("")
	s.Vault.Fail("")
}

// left returns how many tokens have left K19.
func (s *stage) left() int {
	s.t.Helper()
	var count int
	if err := s.query("SELECT count(*) FROM token WHERE has_left", &count); err != nil {
		s.t.Fatal(err)
	}
	return count
}

// namesTheStep reports whether a token names the person, the agent and the step of the access token.
func namesTheStep(claims tokens.Claims, token callctx.Token) bool {
	return claims.Subject == token.Subject && *claims.Actor == *token.Actor && claims.Area == token.Area &&
		claims.Delegation == token.Delegation && claims.Step == *token.Step
}

func TestK11GetsATokenForTheStepOfAnAgent(t *testing.T) {
	made := start(t)
	made.agree()
	token, key := agentStep(1), string(wire.NewID())
	body := made.decide(token, nil)
	first, refused := made.issue(token, key, body)
	if refused != "" {
		t.Fatal(refused)
	}
	claims := made.read(first.Token)
	if claims.ID != first.ID || claims.Issuer != "spiffe://test/k19" || claims.Expires-claims.IssuedAt != 120 {
		t.Errorf("claims %+v", claims)
	}
	if !namesTheStep(claims, token) || claims.Confirmation.Thumbprint != thumbprint {
		t.Errorf("the token says who and where with %+v", claims)
	}
	made.expectState(first.ID, ledger.Reserved, "")
	second, refused := made.issue(token, key, body)
	if refused != "" || made.read(second.Token).ID != first.ID || second.Evidence != first.Evidence {
		t.Errorf("the same request: %q, %+v instead of %+v", refused, second, first)
	}
	proof := made.entries("h.token.issued", 1)
	if len(proof) != 1 || !strings.Contains(proof[0], string(first.ID)) || !strings.Contains(proof[0], `"attempt":1`) {
		t.Errorf("proof %q", proof)
	}
}

func TestNobodyIsPassedOver(t *testing.T) {
	made := start(t)
	made.agree()
	// With the first token, K19 has the public keys it needs, so that K18 is only missing for a signature.
	first := agentStep(1)
	if _, refused := made.issue(first, "the first one", made.decide(first, nil)); refused != "" {
		t.Fatal(refused)
	}
	cases := map[string]struct {
		disagree func()
		wanted   string
	}{
		"K03 denies":             {func() { made.Rules.Allow(nil) }, "forbidden.denied"},
		"K03 is halted":          {func() { made.Rules.Fail("halted.evidence") }, "halted.provider"},
		"the reservation ended":  {func() { made.budget.set("expired", 0, "") }, "forbidden.reservation"},
		"it is not that of Anna": {func() { made.budget.set("", 0, notHers) }, "forbidden.reservation"},
		"it ends too soon":       {func() { made.budget.set("open", 8*time.Second, "") }, "forbidden.too_late"},
		"K16 is halted":          {func() { made.budget.set("", 0, "halted.provider") }, "halted.provider"},
		"K02 is halted":          {func() { made.Issuer.Fail("temporarily_unavailable") }, "halted.provider"},
		"K13 is halted":          {func() { made.Chain.Fail("halted.provider") }, "halted.evidence"},
		"K18 is halted":          {func() { made.Vault.Fail("halted.provider") }, "halted.keys"},
	}
	for name, each := range cases {
		token, key, before := agentStep(1), string(wire.NewID()), made.left()
		body := made.decide(token, nil)
		each.disagree()
		if issued, refused := made.issue(token, key, body); refused != each.wanted || issued.Token != "" {
			t.Errorf("%s: %q instead of %q", name, refused, each.wanted)
		}
		if left := made.left(); left != before {
			t.Errorf("%s, and %d tokens have left instead of %d", name, left, before)
		}
		made.agree()
		if _, refused := made.issue(token, key, body); refused != "" || made.left() != before+1 {
			t.Errorf("%s no more, and the same request gets %q", name, refused)
		}
	}
	if issued := len(made.entries("h.token.issued", made.left())); issued != made.left() {
		t.Errorf("%d tokens have left, and %d are proven", made.left(), issued)
	}
}

// An emergency rotation of the keys of K11 and K19 stops nobody. While K18 does not say which keys count, K19 halts
// and does not call the decision of K11 wrong.
func TestNewKeysCountAtOnce(t *testing.T) {
	made := start(t)
	made.agree()
	first, second := agentStep(1), agentStep(1)
	before, refused := made.issue(first, "with the old keys", made.decide(first, nil))
	if refused != "" {
		t.Fatal(refused)
	}
	for _, purpose := range []string{decisions.Purpose, tokens.Purpose} {
		made.Vault.Lock(purpose, "forbidden.state")
		made.Vault.Renew(purpose)
	}
	body := made.decide(second, nil)
	made.Vault.Fail("halted.provider")
	if _, refused := made.issue(second, "with new keys", body); refused != "halted.keys" {
		t.Errorf("without K18: %q", refused)
	}
	made.Vault.Fail("")
	time.Sleep(2 * time.Second) // K18 is asked again two seconds after it has not answered
	after, refused := made.issue(second, "with new keys", body)
	if refused != "" {
		t.Fatalf("with new keys: %q", refused)
	}
	if claims := made.read(after.Token); claims.ID != after.ID || after.ID == before.ID {
		t.Errorf("claims %+v", claims)
	}
}

func TestAnAttemptGetsOneToken(t *testing.T) {
	made := start(t)
	made.agree()
	token, key := agentStep(1), string(wire.NewID())
	body := made.decide(token, nil)
	first, refused := made.issue(token, key, body)
	if refused != "" {
		t.Fatal(refused)
	}
	retry := token
	step := *token.Step
	step.Attempt = 2
	retry.Step = &step
	again := made.decide(retry, nil)
	again["retry_of"] = map[string]any{"sequence": 12, "hash": wire.SHA256([]byte("t.step"))}
	expect := func(what, wanted, got string) {
		t.Helper()
		if got != wanted {
			t.Errorf("%s: %q instead of %q", what, got, wanted)
		}
	}
	_, refused = made.issue(token, key, made.decide(token, nil))
	expect("the key of another request", "conflict.idempotency", refused)
	_, refused = made.issue(token, string(wire.NewID()), made.decide(token, nil))
	expect("another decision for the attempt", "conflict.step_taken", refused)
	_, refused = made.issue(agentStep(1), string(wire.NewID()), body)
	expect("the decision for another step", "forbidden.decision", refused)
	_, refused = made.issue(retry, string(wire.NewID()), made.decide(retry, nil))
	expect("a second attempt that does not name the first", "invalid.request", refused)
	unreadable := maps.Clone(again)
	unreadable["retry_of"] = map[string]any{"sequence": 12, "hash": "sha256:a"}
	_, refused = made.issue(retry, string(wire.NewID()), unreadable)
	expect("a second attempt whose hash is none", "invalid.request", refused)
	_, refused = made.issue(retry, string(wire.NewID()), again)
	expect("a second attempt while the first can still succeed", "conflict.outcome_unresolved", refused)
	expect("the end of the first token", "", made.call("k11", "revoke", about(first.ID, "withdrawn"), nil))
	_, refused = made.issue(token, key, body)
	expect("the request for a token that was withdrawn", "conflict.token_state", refused)
	second, refused := made.issue(retry, string(wire.NewID()), again)
	expect("the second attempt", "", refused)
	if refused == "" && made.read(second.Token).RetryOf.Sequence != 12 {
		t.Error("the second token does not name the entry of the first attempt")
	}
}

func TestAHaltStopsNewTokens(t *testing.T) {
	made := start(t)
	made.agree()
	answers := func(wanted string) func() bool {
		return func() bool {
			token := agentStep(1)
			_, refused := made.issue(token, string(wire.NewID()), made.decide(token, nil))
			return refused == wanted
		}
	}
	for _, each := range []halt.Halt{
		{Scope: halt.Tool, Target: "erp-payments"}, {Scope: halt.ActionType, Target: "payment.create"},
		{Scope: halt.Agent, Target: string(helper)}, {Scope: halt.Key, Target: "k19.action-token/post-quantum@1"},
		{Scope: halt.Installation, State: halt.Observation},
	} {
		name := fmt.Sprintf("a halt of %s %s", each.Scope, each.Target)
		made.Halts.Set(each)
		made.wait(name, answers("halted.halt"))
		made.Halts.Set()
		made.wait("the end of "+name, answers(""))
	}
}
