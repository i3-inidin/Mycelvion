// An action token on its way back from the agent: what it says, its use and its end (K11 LLD 4; contract
// k19.action-token-claims.v1).

package tokens

import (
	"context"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k11-action/src/domain/execution"
)

const (
	// signedFor is the purpose of K18 under which K19 signs action tokens, and passKind the type of one in its
	// header.
	signedFor = "k19.action-token"
	passKind  = "mycelvion-action+jwt"

	// consumed and invalid are states of a token at K19: it was used, or nobody can use it any more.
	consumed = "consumed"
	invalid  = "invalid"
)

var (
	//go:embed generated/k19.action-token-claims.v1.json
	passText []byte

	// Pass is the form of what an action token says.
	Pass = contract.MustLoad(passText)
)

// said is what K11 reads in an action token. The rest of it is for K19, which looks at it when the token is
// used, and for guardians.
type said struct {
	ID           wire.ID              `json:"jti"`
	Subject      wire.Pseudonym       `json:"sub"`
	Actor        *callctx.Actor       `json:"act"`
	Confirmation callctx.Confirmation `json:"cnf"`
	Action       string               `json:"action"`
	Tool         string               `json:"tool"`
	Target       string               `json:"target"`
	Parameters   wire.Hash            `json:"params"`
	Decisions    struct {
		Declaration wire.ID `json:"k11"`
	} `json:"decisions"`
	Expires int64 `json:"exp"`
}

// Read implements execution.Tokens.
func (t *Tokens) Read(ctx context.Context, text string) (execution.Pass, error) {
	set, err := t.keys.KeySet(ctx, signedFor)
	if err != nil {
		return execution.Pass{}, err
	}
	message, err := jose.VerifyCompact(text, jose.Expectation{
		Type: passKind, Algorithms: []jose.Algorithm{jose.MLDSA65}, Key: jose.KeysOf(set, signedFor),
	})
	if err != nil {
		return execution.Pass{}, fmt.Errorf("%w: %w", execution.ErrToken, err)
	}
	var read said
	if err := errors.Join(Pass.CheckDocument(message.Payload), json.Unmarshal(message.Payload, &read)); err != nil {
		return execution.Pass{}, t.catalogue.New("internal.bad_response",
			problem.WithCause(fmt.Errorf("K19 has signed something that is no action token: %w", err)))
	}
	return execution.Pass{
		ID: read.ID, Declaration: read.Decisions.Declaration, Subject: read.Subject,
		Acting: (&callctx.Token{Actor: read.Actor}).Acting(), Key: read.Confirmation.Thumbprint,
		Action: read.Action, Tool: read.Tool, Target: read.Target, Params: read.Parameters,
		Expires: time.Unix(read.Expires, 0),
	}, nil
}

// state is what K19 says about a token.
type state struct {
	ID    wire.ID `json:"jti"`
	State string  `json:"state"`
}

// Consume implements execution.Tokens. K19 is asked once: when its answer gets lost, the token may be used up.
func (t *Tokens) Consume(ctx context.Context, token wire.ID, params wire.Hash) error {
	var left state
	_, err := t.calls.Call(ctx, "consume", client.Input{
		Path: map[string]string{"jti": string(token)}, Body: map[string]wire.Hash{"params": params},
	}, &left)
	if err != nil {
		return err
	}
	if left.ID != token || left.State != consumed {
		return t.catalogue.New("internal.bad_response",
			problem.WithCause(fmt.Errorf("after the use of %s K19 says that %s is %s", token, left.ID, left.State)))
	}
	return nil
}

// Spent implements execution.Tokens. K19 has given out every token of K11, so one that it does not know was
// lost there, and nobody can say whether it was used.
func (t *Tokens) Spent(ctx context.Context, token wire.ID) (bool, error) {
	left, err := t.end(ctx, token)
	return left != invalid, err
}

// Revoke implements declaration.Tokens. Nobody can use a token that K19 does not know, and if it had been used,
// the declaration would say so.
func (t *Tokens) Revoke(ctx context.Context, token wire.ID) (bool, error) {
	left, err := t.end(ctx, token)
	return left == consumed, err
}

// end lets nobody use a token any more. It returns the state of the token afterwards, or nothing when K19 does
// not know the token.
func (t *Tokens) end(ctx context.Context, token wire.ID) (string, error) {
	var left state
	_, err := t.calls.Call(ctx, "revoke", client.Input{
		Path: map[string]string{"jti": string(token)}, Body: map[string]string{"reason": "withdrawn"},
	}, &left)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return "", nil
	}
	return left.State, err
}
