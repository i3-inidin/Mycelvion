// The world of the tests: everybody who has to agree to a token, in memory. It notes who was asked in
// which order, and the test can let something happen before any step.

package issuing_test

import (
	"context"
	"crypto/mldsa"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/evidence"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/halt"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/issuing"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/ledger"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

const (
	anna   wire.Pseudonym = "p-01h2xcejqtf2nbrexx3vqjhp41"
	helper wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp42"
	target                = "erp:company-01"
	// thumbprint is that of the key of the agent's runtime.
	thumbprint = "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"
	signingKey = "k19.action-token/main@4"
)

// noon is the time of every test.
var noon = time.Date(2026, 1, 14, 12, 0, 0, 0, time.UTC)

// world plays all the others.
type world struct {
	t       *testing.T
	gateway *jose.LocalSigner
	call    callctx.Call
	// before runs before every step; its error lets the step fail.
	before func(step string) error

	steps    []string
	halted   []halt.Use
	position ledger.Position
	tokens   map[wire.ID]ledger.Token
	taken    []revocations.Revocation
	proven   []evidence.Entry
	// runs are those to which the proofs belong.
	runs []wire.ID
}

// newWorld returns a world in which everybody agrees to a payment by Anna's agent.
func newWorld(t *testing.T) *world {
	t.Helper()
	private, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		t.Fatal(err)
	}
	gateway, err := jose.NewLocalSigner("k11.decision/main@1", private)
	if err != nil {
		t.Fatal(err)
	}
	return &world{
		t: t, gateway: gateway, before: func(string) error { return nil }, tokens: map[wire.ID]ledger.Token{},
		position: ledger.Position{Epoch: noon.Unix() - 3600, Number: 5},
		call: callctx.Call{Purpose: "act-on-behalf", Run: wire.NewID(), Token: &callctx.Token{
			Subject: anna, Actor: &callctx.Actor{Subject: helper, Runtime: wire.NewID()}, Area: "finance",
			Delegation: wire.NewID(), Step: &callctx.Step{Plan: wire.NewID(), Number: 3, Attempt: 1, Target: target},
			AuthTime: noon.Unix() - 600, IssuedAt: noon.Unix() - 20, Expires: noon.Unix() + 160,
		}},
	}
}

// issuer returns the use case in this world.
func (w *world) issuer() *issuing.Issuer {
	return &issuing.Issuer{
		Name: "spiffe://test/k19", Now: func() time.Time { return noon },
		Keys: w, Halts: w, Rights: w, Reservations: w, Ledger: w, Proofs: w, Signer: w,
	}
}

// request returns what K11 asks for, with changes to its decision.
func (w *world) request(key string, changes map[string]any) issuing.Request {
	w.t.Helper()
	token := w.call.Token
	content := map[string]any{
		"jti": wire.NewID(), "iat": noon.Unix(), "exp": noon.Unix() + 60, "result": "allow",
		"declaration": wire.NewID(), "sub": anna, "act": helper, "del": token.Delegation, "area": token.Area,
		"purpose": w.call.Purpose, "stp": token.Step, "action": "payment.create", "tool": "erp-payments@3.2.0",
		"target": target, "mode": "write", "params": wire.SHA256([]byte("{}")), "lifetime_s": 120,
		"k03": wire.NewID(), "k16": wire.NewID(), "policy": "4.2", "rulebook": "9f2c", "rules": []string{},
	}
	maps.Copy(content, changes)
	payload, err := json.Marshal(content)
	if err != nil {
		w.t.Fatal(err)
	}
	signed, err := jose.SignCompact(w.t.Context(), w.gateway, jose.Header{Type: "mycelvion-decision+jwt"}, payload)
	if err != nil {
		w.t.Fatal(err)
	}
	return issuing.Request{
		Name: wire.SHA256([]byte(key)), Content: wire.SHA256([]byte(signed)), Decision: signed, Runtime: thumbprint,
		Question: decision.Question{
			Action: "payment.create", Resource: decision.Resource{Type: "Target", ID: target},
		},
	}
}

// step notes a step and lets the test do something before it.
func (w *world) step(name string) error {
	w.steps = append(w.steps, name)
	return w.before(name)
}

// Published implements issuing.Keys.
func (w *world) Published(purpose string) jose.Keys {
	return func(ctx context.Context, check func(jose.KeySet) error) error {
		if err := w.step("keys of " + purpose); err != nil {
			return fmt.Errorf("%w: %w", jose.ErrNoKeys, err)
		}
		set, err := jose.NewKeySet(w.gateway.Public())
		if err != nil {
			w.t.Fatal(err)
		}
		return set.Check(ctx, check)
	}
}

// CheckUse implements issuing.Halts.
func (w *world) CheckUse(_ callctx.Call, uses ...halt.Use) *problem.Problem {
	covered := slices.ContainsFunc(uses, func(use halt.Use) bool { return slices.Contains(w.halted, use) })
	if err := w.step("halts"); err != nil || covered {
		return servicetest.Catalogue(w.t, "k19").New("halted.halt", problem.WithCause(err))
	}
	return nil
}

// Require implements issuing.Rights.
func (w *world) Require(context.Context, decision.Question) error { return w.step("rights") }

// Held implements issuing.Reservations.
func (w *world) Held(context.Context, wire.ID) (time.Time, error) {
	return noon.Add(time.Hour), w.step("reservation")
}

// Position implements issuing.Ledger.
func (w *world) Position(context.Context) (ledger.Position, error) {
	err := w.step("position")
	return w.position, err
}

// Reserve implements issuing.Ledger. Every token of a test is for the same plan step.
func (w *world) Reserve(_ context.Context, wish ledger.Token) (ledger.Token, error) {
	if err := w.step("reserve"); err != nil {
		return ledger.Token{}, err
	}
	made, err := ledger.Admit(wish, slices.Collect(maps.Values(w.tokens)), noon)
	if err != nil {
		return ledger.Token{}, err
	}
	for _, each := range made.Replaced {
		w.tokens[each.Claims.ID] = each.End(revocations.Replaced)
	}
	w.tokens[made.Token.Claims.ID] = made.Token
	return made.Token, nil
}

// Leave implements issuing.Ledger.
func (w *world) Leave(_ context.Context, id wire.ID, key string) (ledger.Token, error) {
	if err := w.step("leave"); err != nil {
		return ledger.Token{}, err
	}
	gone, err := w.tokens[id].Signed(key).Leave(w.position.Epoch, w.taken, noon)
	if err == nil {
		w.tokens[id] = gone
	}
	return gone, err
}

// Write implements issuing.Proofs.
func (w *world) Write(ctx context.Context, entry evidence.Entry) (wire.EvidenceRef, error) {
	if err := w.step("proof"); err != nil {
		return wire.EvidenceRef{}, err
	}
	call, _ := callctx.From(ctx)
	w.proven, w.runs = append(w.proven, entry), append(w.runs, call.Run)
	return wire.EvidenceRef{Sequence: 7, Hash: wire.SHA256([]byte(entry.Key))}, nil
}

// Sign implements issuing.Signer.
func (w *world) Sign(_ context.Context, claims []byte) (signed, key string, err error) {
	return "signed " + string(claims), signingKey, w.step("signature")
}

// closePlan ends everything about the plan, as K02 has it.
func (w *world) closePlan() {
	w.position.Number++
	closed := revocations.Revocation{
		Reach:  revocations.Reach{Scope: revocations.Plan, Target: string(w.call.Token.Step.Plan)},
		Reason: revocations.PlanClosed, Number: w.position.Number,
	}
	w.taken = append(w.taken, closed)
	for id, each := range w.tokens {
		if closed.Ends(each.Basis) {
			w.tokens[id] = each.End(closed.Reason)
		}
	}
}

// usable returns how many tokens can be used.
func (w *world) usable() (count int) {
	for _, each := range w.tokens {
		if each.Left && each.Open(noon) {
			count++
		}
	}
	return count
}
