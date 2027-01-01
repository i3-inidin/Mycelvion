// Package tokens gets the action token for a declaration from K19, reads it when the agent brings it back, and
// has K19 use it up or end it (K11 LLD 3.1, 3.3 and 4; contract k19.action-token.v1). K19 believes nobody's
// word: it takes the action from a decision that K11 has signed, and asks K03 and K16 itself.
package tokens

import (
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/declaration"
)

// timeout bounds one request. K19 asks K16, K03, K13 and K18 before it answers, and an answer that nobody
// waits for costs the attempt: K19 gives it no second token.
const timeout = 10 * time.Second

var (
	//go:embed generated/k19.action-token.v1.json
	contractText []byte

	// Contract is the interface of K19.
	Contract = contract.MustLoad(contractText)
)

// Provider describes K19 for a client.
func Provider(address string) client.Provider {
	return client.Provider{
		Workload: "k19", Address: address, Contract: Contract, Failure: "halted.provider", Timeout: timeout,
	}
}

// Keys signs what K11 says, and gives out the keys with which others sign; keys.Service does.
type Keys interface {
	Signer(purpose string) jose.Signer
	Published(purpose string) jose.Keys
}

// Tokens are those of K19. It implements declaration.Tokens and execution.Tokens.
type Tokens struct {
	calls     *client.Client
	keys      Keys
	catalogue *problem.Catalogue
}

// New returns the tokens of K19. The client is one for Provider.
func New(calls *client.Client, keys Keys, catalogue *problem.Catalogue) *Tokens {
	return &Tokens{calls: calls, keys: keys, catalogue: catalogue}
}

// wish is what K19 has to know for a token.
type wish struct {
	Decision string            `json:"decision"`
	Question decision.Question `json:"question"`
	// Runtime is the thumbprint of the key of the agent's step token.
	Runtime string           `json:"runtime_key"`
	RetryOf wire.EvidenceRef `json:"retry_of,omitzero"`
}

// Issue implements declaration.Tokens. A declaration that is decided again gets a new key, because it has a
// new decision.
func (t *Tokens) Issue(ctx context.Context, order declaration.Order) (declaration.Token, error) {
	signed, err := sign(ctx, t.keys.Signer(Purpose), order, time.Now())
	if err != nil {
		return declaration.Token{}, err
	}
	declared := order.Declaration
	var issued struct {
		Token   string         `json:"token"`
		ID      wire.ID        `json:"jti"`
		Expires wire.Timestamp `json:"expires"`
	}
	_, err = t.calls.Call(ctx, "issue", client.Input{
		Header: http.Header{"Idempotency-Key": {fmt.Sprintf("%s-%d", declared.ID, declared.Round)}},
		Body: wish{
			Decision: signed, Question: order.Question, Runtime: order.Call.Token.Confirmation.Thumbprint,
			RetryOf: declared.RetryOf,
		},
	}, &issued)
	if err != nil {
		return declaration.Token{}, t.refusal(err)
	}
	return declaration.Token{ID: issued.ID, Text: issued.Token, Expires: issued.Expires.Time}, nil
}

// meanings say what a refusal of K19 means for the declaration.
var meanings = map[string]error{
	"forbidden.denied":            declaration.ErrDenied,
	"forbidden.too_late":          declaration.ErrStepUsed,
	"conflict.step_taken":         declaration.ErrStepUsed,
	"conflict.outcome_unresolved": declaration.ErrBusy,
}

// refusal returns what K19 means. Another decision than K11 has made, or a reservation that is gone after
// some seconds, is a defect and nothing the agent is not allowed to do.
func (t *Tokens) refusal(err error) error {
	received, answered := client.Received(err)
	if !answered {
		return err
	}
	_, reason, _ := strings.Cut(received.Code, ".")
	// K19 has no reason of its own to deny an action: it names the entry of K03 then. With an origin somebody has
	// refused a question of K19, and its entry is about that.
	if reason == "forbidden.denied" && received.Origin == nil && received.Evidence != nil {
		return &declaration.DeniedError{Access: *received.Evidence, Cause: err}
	}
	if meaning, known := meanings[reason]; known {
		return fmt.Errorf("%w: %w", meaning, err)
	}
	if reason == "forbidden.decision" || reason == "forbidden.reservation" {
		return t.catalogue.New("internal.unexpected", problem.Via("k19", "issue", received))
	}
	return err
}
