// K19: it takes only what K11 has signed about the call, and gives an attempt one token.

package neighbourstest

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/keys"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/trusttest"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/adapters/tokens"
)

const (
	// tokenPurpose is the purpose of K18 under which K19 signs, and tokenType the type of what it signs.
	tokenPurpose = "k19.action-token"
	tokenType    = "mycelvion-action+jwt"
)

// Decided is what a signed decision says, as far as the tests need it.
type Decided struct {
	Declaration wire.ID        `json:"declaration"`
	Subject     wire.Pseudonym `json:"sub"`
	Acting      wire.Pseudonym `json:"act"`
	Area        wire.Area      `json:"area"`
	Purpose     string         `json:"purpose"`
	Step        callctx.Step   `json:"stp"`
	Action      string         `json:"action"`
	Tool        string         `json:"tool"`
	Target      string         `json:"target"`
	Mode        string         `json:"mode"`
	Parameters  wire.Hash      `json:"params"`
	Lifetime    int            `json:"lifetime_s"`
	Access      wire.ID        `json:"k03"`
	Reservation wire.ID        `json:"k16"`
	Approval    wire.ID        `json:"approval"`
	Policy      string         `json:"policy"`
	Rulebook    string         `json:"rulebook"`
	Rules       []string       `json:"rules"`
}

// Order is a request for a token that K19 has taken.
type Order struct {
	Decision string            `json:"decision"`
	Question decision.Question `json:"question"`
	Runtime  string            `json:"runtime_key"`
	RetryOf  *wire.EvidenceRef `json:"retry_of"`

	// Decided is what the decision says.
	Decided Decided `json:"-"`
	// Key names the request.
	Key string `json:"-"`
	// Token is the one K19 has given for it, and State what has become of that.
	Token wire.ID `json:"-"`
	State string  `json:"-"`
}

// Tokens is K19.
type Tokens struct {
	neighbour

	keys   *keys.Service
	orders []*Order
}

// NewTokens starts K19 without any token.
func NewTokens(t *testing.T, kernel *trusttest.Kernel) *Tokens {
	t.Helper()
	made := &Tokens{neighbour: newNeighbour(t, problem.MustLoad("k19", tokenErrors))}
	made.keys = keys.NewService(kernel.Client("k19", keys.Provider(kernel.Vault.Address), nil), made.catalogue)
	made.serve(kernel, tokens.Contract, server.Handlers{"issue": made.issue, "revoke": made.revoke})
	return made
}

// Orders returns what K19 has given tokens for.
func (s *Tokens) Orders() []Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := make([]Order, len(s.orders))
	for index, each := range s.orders {
		found[index] = *each
	}
	return found
}

// Use uses a token up, as an execution does.
func (s *Tokens) Use(token wire.ID) {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	used := s.find(func(each *Order) bool { return each.Token == token })
	if used == nil {
		s.t.Fatalf("K19 has given out no token %s", token)
	}
	used.State = "consumed"
}

// find returns the first order that matches, or nil. The caller holds the lock.
func (s *Tokens) find(matches func(*Order) bool) *Order {
	for _, each := range s.orders {
		if matches(each) {
			return each
		}
	}
	return nil
}

// issue answers the operation of the same name.
func (s *Tokens) issue(ctx context.Context, request *server.Request) (*server.Answer, error) {
	wanted := &Order{Key: request.Header.Get("Idempotency-Key"), Token: wire.NewID(), State: "reserved"}
	if err := request.Decode(wanted); err != nil {
		return nil, err
	}
	if err := s.check(ctx, request.Call, wanted); err != nil {
		return nil, s.catalogue.New("forbidden.decision", problem.WithCause(err))
	}
	step := wanted.Decided.Step
	if (step.Attempt > 1) != (wanted.RetryOf != nil) {
		return nil, s.catalogue.New("invalid.request")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch known := s.find(func(each *Order) bool { return each.Decided.Step == step }); {
	case known == nil:
		s.orders = append(s.orders, wanted)
	case known.Key != wanted.Key:
		return nil, s.catalogue.New("conflict.step_taken")
	default:
		wanted = known
	}
	payload, err := json.Marshal(map[string]any{"jti": wanted.Token})
	if err != nil {
		return nil, err
	}
	signed, err := jose.SignCompact(ctx, s.keys.Signer(tokenPurpose), jose.Header{Type: tokenType}, payload)
	if err != nil {
		return nil, err
	}
	end := time.Now().Add(time.Duration(wanted.Decided.Lifetime) * time.Second)
	return server.JSON(http.StatusCreated, map[string]any{
		"token": signed, "jti": wanted.Token, "expires": wire.At(end), "evidence": proof,
	}), nil
}

// check reads a decision as K19 does: K11 must have signed it, it must match its contract, and it must be
// about this call and about what K03 was asked.
func (s *Tokens) check(ctx context.Context, call callctx.Call, wanted *Order) error {
	set, err := s.keys.KeySet(ctx, tokens.Purpose)
	if err != nil {
		return err
	}
	message, err := jose.VerifyCompact(wanted.Decision, jose.Expectation{
		Type: "mycelvion-decision+jwt", Algorithms: []jose.Algorithm{jose.MLDSA65},
		Key: jose.KeysOf(set, tokens.Purpose),
	})
	if err != nil {
		return err
	}
	if err := tokens.Decision.CheckDocument(message.Payload); err != nil {
		return err
	}
	if err := json.Unmarshal(message.Payload, &wanted.Decided); err != nil {
		return err
	}
	decided, token := wanted.Decided, call.Token
	switch {
	case token == nil || token.Step == nil || decided.Step != *token.Step || decided.Target != token.Step.Target:
		return errors.New("it is about another step")
	case decided.Subject != token.Subject || decided.Acting != token.Acting() || decided.Area != token.Area:
		return errors.New("it is about somebody else")
	case decided.Purpose != call.Purpose:
		return fmt.Errorf("it has the purpose %s", decided.Purpose)
	case wanted.Question.Action != decided.Action || wanted.Question.Resource.ID != decided.Target:
		return fmt.Errorf("K03 was asked about %s", wanted.Question.Action)
	}
	return nil
}

// revoke answers the operation of the same name.
func (s *Tokens) revoke(_ context.Context, request *server.Request) (*server.Answer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.find(func(each *Order) bool { return string(each.Token) == request.Path["jti"] })
	if found == nil {
		return nil, s.catalogue.New("invalid.not_found")
	}
	state := map[string]any{"jti": found.Token, "epoch": 1, "expires": wire.Now()}
	if found.State != "consumed" {
		found.State, state["reason"] = "invalid", "withdrawn"
	}
	state["state"] = found.State
	return server.JSON(http.StatusOK, state), nil
}
