// The neighbours of K19 besides the trust kernel: K16, which has the reservations, and K11, which decides
// about an action and asks for the token.

package main

import (
	"context"
	"encoding/json/v2"
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/adapters/budget"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/decisions"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/tokens"
)

// helper is Anna's agent.
const helper wire.Pseudonym = "a-01h2xcejqtf2nbrexx3vqjhp42"

const (
	target = "erp:company-01"
	// thumbprint is that of the key of the agent's runtime.
	thumbprint = "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"
)

// reservations stands in for K16: every reservation is as the test says.
type reservations struct {
	mu    sync.Mutex
	state string
	left  time.Duration
	// refusal is the reason of an error, if K16 does not answer.
	refusal string
}

// notHers is how K16 refuses the reservation of somebody else.
const notHers = "forbidden.reservation"

// set says how every reservation is from now on.
func (r *reservations) set(state string, left time.Duration, refusal string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state, r.left, r.refusal = state, left, refusal
}

// serve starts the stand-in and returns its address.
func (r *reservations) serve(made *stage) string {
	catalogue := servicetest.Catalogue(made.t, "k16")
	return made.Serve("k16", server.Settings{
		Catalogue: catalogue, Verifier: made.Issuer.Verifier("k16"),
		Provided: []server.Provided{{Contract: budget.Contract, Handlers: server.Handlers{
			"getReservation": func(_ context.Context, request *server.Request) (*server.Answer, error) {
				r.mu.Lock()
				defer r.mu.Unlock()
				switch r.refusal {
				case "":
				case notHers:
					// The catalogue of the stand-in has only the shared reasons.
					refused := catalogue.New("forbidden.denied")
					refused.Code = "k16." + notHers
					return nil, refused
				default:
					return nil, catalogue.New(r.refusal)
				}
				return server.JSON(http.StatusOK, map[string]any{
					"id": request.Path["reservation"], "state": r.state, "expires": wire.At(time.Now().Add(r.left)),
				}), nil
			},
		}}},
	})
}

// agentStep returns the claims of the access token for an attempt of a step, in a new plan of Anna's agent.
func agentStep(attempt int) callctx.Token {
	return callctx.Token{
		Subject: anna, Actor: &callctx.Actor{Subject: helper, Runtime: wire.NewID()}, Area: "finance",
		Delegation: wire.NewID(), Autonomy: "supervised",
		Step: &callctx.Step{Plan: wire.NewID(), Number: 1, Attempt: attempt, Target: target},
	}
}

// keysOf returns the keys of K18 as K11 gets them.
func (s *stage) keysOf() *keys.Service {
	s.t.Helper()
	return keys.NewService(s.Client("k11", keys.Provider(s.Vault.Address), nil), servicetest.Catalogue(s.t, "k11"))
}

// decide returns what K11 sends for a step: the decision that it has signed, with changes, and what it has
// asked K03.
func (s *stage) decide(token callctx.Token, changes map[string]any) map[string]any {
	s.t.Helper()
	now := time.Now().Unix()
	content := map[string]any{
		"jti": wire.NewID(), "iat": now, "exp": now + 60, "result": "allow", "declaration": wire.NewID(),
		"sub": token.Subject, "act": token.Acting(), "del": token.Delegation, "area": token.Area,
		"purpose": "operations", "stp": token.Step, "action": "payment.create", "tool": "erp-payments@3.2.0",
		"target": target, "mode": "write", "params": wire.SHA256([]byte("payment")), "lifetime_s": 120,
		"k03": wire.NewID(), "k16": wire.NewID(), "policy": "4.2", "rulebook": "9f2c", "rules": []string{},
	}
	maps.Copy(content, changes)
	payload, err := json.Marshal(content)
	if err != nil {
		s.t.Fatal(err)
	}
	signed, err := jose.SignCompact(servicetest.Run(s.t), s.keysOf().Signer(decisions.Purpose),
		jose.Header{Type: "mycelvion-decision+jwt"}, payload)
	if err != nil {
		s.t.Fatal(err)
	}
	return map[string]any{
		"decision": signed, "runtime_key": thumbprint, "question": map[string]any{
			"action": "payment.create", "resource": map[string]string{"type": "Target", "id": target},
		},
	}
}

// answered is what K11 gets for a request.
type answered struct {
	Token    string           `json:"token"`
	ID       wire.ID          `json:"jti"`
	Expires  wire.Timestamp   `json:"expires"`
	Evidence wire.EvidenceRef `json:"evidence"`
}

// issue asks for a token as K11 does. It returns the token, or the code of the refusal.
func (s *stage) issue(token callctx.Token, key string, body map[string]any) (made answered, refused string) {
	s.t.Helper()
	input := client.Input{Header: http.Header{"Idempotency-Key": {key}}, Body: body}
	refused = s.callAs(token, "k11", "issue", input, &made)
	return made, refused
}

// read returns the claims of a token if K19 has signed it.
func (s *stage) read(signed string) tokens.Claims {
	s.t.Helper()
	set, err := s.keysOf().KeySet(s.t.Context(), tokens.Purpose)
	if err != nil {
		s.t.Fatal(err)
	}
	message, err := jose.VerifyCompact(signed, jose.Expectation{
		Type: tokens.Kind, Algorithms: []jose.Algorithm{jose.MLDSA65}, Key: jose.KeysOf(set, tokens.Purpose),
	})
	if err != nil {
		s.t.Fatal(err)
	}
	var claims tokens.Claims
	if err := json.Unmarshal(message.Payload, &claims); err != nil {
		s.t.Fatal(err)
	}
	return claims
}
