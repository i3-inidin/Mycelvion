package decisions_test

import (
	"crypto/mldsa"
	"encoding/json/v2"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/decisions"
)

const (
	anna   wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	helper wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp42"
	other  wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp43"
	target                = "erp:company-01"
	kind                  = "mycelvion-decision+jwt"
)

// noon is the time of every test.
var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// gateway is K11 with its key.
type gateway struct {
	t      *testing.T
	signer *jose.LocalSigner
	keys   jose.KeySet
	step   callctx.Step
	grant  wire.ID
}

func newGateway(t *testing.T) *gateway {
	t.Helper()
	signer := named(t, "k11.decision/main@1")
	keys, err := jose.NewKeySet(signer.Public())
	if err != nil {
		t.Fatal(err)
	}
	step := callctx.Step{Plan: wire.NewID(), Number: 3, Attempt: 1, Target: target}
	return &gateway{t: t, signer: signer, keys: keys, step: step, grant: wire.NewID()}
}

// content is a decision about a payment, with changes.
func (g *gateway) content(changes map[string]any) map[string]any {
	content := map[string]any{
		"jti": wire.NewID(), "iat": noon.Unix(), "exp": noon.Unix() + 60, "result": "allow",
		"declaration": wire.NewID(), "sub": anna, "act": helper, "del": g.grant, "area": "finance",
		"purpose": "act-on-behalf", "stp": g.step, "action": "payment.create", "tool": "erp-payments@3.2.0",
		"target": target, "mode": "write", "params": wire.SHA256([]byte("{}")), "lifetime_s": 120,
		"k03": wire.NewID(), "k16": wire.NewID(), "policy": "4.2", "rulebook": "9f2c", "rules": []string{},
	}
	maps.Copy(content, changes)
	return content
}

// sign signs a content as K11 does.
func (g *gateway) sign(signer jose.Signer, typed string, content map[string]any) string {
	g.t.Helper()
	payload, err := json.Marshal(content)
	if err != nil {
		g.t.Fatal(err)
	}
	text, err := jose.SignCompact(g.t.Context(), signer, jose.Header{Type: typed}, payload)
	if err != nil {
		g.t.Fatal(err)
	}
	return text
}

// decided returns a decision that was read.
func (g *gateway) decided(changes map[string]any) decisions.Decision {
	g.t.Helper()
	read, err := decisions.Read(g.t.Context(), g.sign(g.signer, kind, g.content(changes)), g.keys.Check, noon)
	if err != nil {
		g.t.Fatal(err)
	}
	return read
}

// call is the call with which K11 hands the decision in.
func (g *gateway) call() callctx.Call {
	step := g.step
	return callctx.Call{Purpose: "act-on-behalf", Token: &callctx.Token{
		Subject: anna, Actor: &callctx.Actor{Subject: helper, Runtime: wire.NewID()}, Area: "finance",
		Delegation: g.grant, Step: &step,
	}}
}

func TestADecisionCountsForAMinute(t *testing.T) {
	made := newGateway(t)
	signed := made.sign(made.signer, kind, made.content(nil))
	for seconds, wanted := range map[int]error{
		-31: decisions.ErrRefused, -30: nil, 0: nil, 59: nil, 60: decisions.ErrRefused,
	} {
		_, err := decisions.Read(t.Context(), signed, made.keys.Check, noon.Add(time.Duration(seconds)*time.Second))
		if !errors.Is(err, wanted) {
			t.Errorf("after %d seconds: %v", seconds, err)
		}
	}
}

func TestOnlyADecisionThatK11HasSignedCounts(t *testing.T) {
	made := newGateway(t)
	genuine := made.sign(made.signer, kind, made.content(nil))
	parts := strings.Split(genuine, ".")
	richer := strings.Split(made.sign(made.signer, kind, made.content(map[string]any{"target": "erp:other"})), ".")
	stranger := named(t, "k11.decision/main@1")
	receipts := named(t, "k11.receipt/main@1")
	keys, err := jose.NewKeySet(made.signer.Public(), receipts.Public())
	if err != nil {
		t.Fatal(err)
	}
	with := func(member string, value any) string {
		return made.sign(made.signer, kind, made.content(map[string]any{member: value}))
	}
	for name, signed := range map[string]string{
		"altered":            parts[0] + "." + richer[1] + "." + parts[2],
		"not signed":         parts[0] + "." + parts[1] + ".",
		"key of a stranger":  made.sign(stranger, kind, made.content(nil)),
		"key for receipts":   made.sign(receipts, kind, made.content(nil)),
		"another kind":       made.sign(made.signer, "mycelvion-receipt+jwt", made.content(nil)),
		"a refusal":          with("result", "deny"),
		"an unknown member":  with("frame", "all"),
		"valid for too long": with("exp", noon.Unix()+61),
	} {
		if _, err := decisions.Read(t.Context(), signed, keys.Check, noon); !errors.Is(err, decisions.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := decisions.Read(t.Context(), genuine, keys.Check, noon); err != nil {
		t.Errorf("the genuine one: %v", err)
	}
}

// Each of these members of the decision has to be that of the call.
func TestADecisionCountsOnlyForItsOwnCall(t *testing.T) {
	made := newGateway(t)
	if err := made.decided(nil).CheckCall(made.call()); err != nil {
		t.Fatalf("its own call: %v", err)
	}
	later := made.step
	later.Attempt = 2
	for name, value := range map[string]any{
		"sub": wire.Pseudonym("p-01h2xcejqtf2nbrexx3vqjhp49"), "act": other, "del": wire.NewID(), "area": "sales",
		"purpose": "case-handling", "stp": later, "target": "erp:company-02",
	} {
		err := made.decided(map[string]any{name: value}).CheckCall(made.call())
		if !errors.Is(err, decisions.ErrRefused) {
			t.Errorf("another %s: %v", name, err)
		}
	}
	without := made.call()
	without.Token.Step = nil
	for name, call := range map[string]callctx.Call{"no step": without, "no token": {Purpose: "act-on-behalf"}} {
		if err := made.decided(nil).CheckCall(call); !errors.Is(err, decisions.ErrRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheQuestionIsAboutTheActionThatWasDecided(t *testing.T) {
	made := newGateway(t)
	question := func(action, packaged, kind, id string) decision.Question {
		return decision.Question{Action: action, ActionType: packaged, Resource: decision.Resource{Type: kind, ID: id}}
	}
	product := made.decided(nil)
	custom := made.decided(map[string]any{"action": "hr.leave-request", "mode": "change"})
	for _, each := range []struct {
		decided decisions.Decision
		asked   decision.Question
		fits    bool
	}{
		{product, question("payment.create", "", "Target", target), true},
		{product, question("mail.send", "", "Target", target), false},
		{product, question("payment.create", "", "Target", "erp:company-02"), false},
		{product, question("payment.create", "", "Tool", target), false},
		{product, question("payment.create", "payment.create", "Target", target), false},
		{custom, question("package.change", "hr.leave-request", "Target", target), true},
		{custom, question("package.write", "hr.leave-request", "Target", target), false},
		{custom, question("package.change", "hr.other", "Target", target), false},
		{custom, question("package.change", "", "Target", target), false},
	} {
		if err := each.decided.CheckQuestion(each.asked); (err == nil) != each.fits {
			t.Errorf("%s of %s: %v", each.asked.Action, each.asked.ActionType, err)
		}
	}
}

// named returns a new key with a name.
func named(t *testing.T, name string) *jose.LocalSigner {
	t.Helper()
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewLocalSigner(name, private)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}
