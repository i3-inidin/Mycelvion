// The tokens with which K02 itself calls others for a person.

package access

import (
	"context"
	"errors"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// Tokens gets the tokens for calls of K02 from K02's own issuer, by the rules that hold for every component
// (K02 LLD 5.4). It implements client.Tokens.
type Tokens struct {
	issuer    *tokens.Issuer
	catalogue *problem.Catalogue
	key       *jose.LocalSigner
}

// NewTokens returns a source of tokens that are bound to a new key, which never leaves the memory of the
// unit. The catalogue is that of K02.
func NewTokens(issuer *tokens.Issuer, catalogue *problem.Catalogue) (*Tokens, error) {
	key, err := jose.GenerateLocalSigner()
	if err != nil {
		return nil, err
	}
	return &Tokens{issuer: issuer, catalogue: catalogue, key: key}, nil
}

// Token implements client.Tokens for the person behind a call.
func (t *Tokens) Token(
	ctx context.Context, call callctx.Call, audience string,
) (string, *jose.LocalSigner, error) {
	issued, err := t.issuer.Issue(ctx, tokens.Request{
		Grant: tokens.Exchange, Audience: audience, Subject: call.Token.Signed(),
		Holder: tokens.Holder{Name: "k02", Key: t.key.Public().Thumbprint()},
	})
	var refused *tokens.Refusal
	if errors.As(err, &refused) {
		// The person has lost the platform since the call began.
		return "", nil, t.catalogue.New("forbidden.denied",
			problem.WithEvidence(refused.Evidence), problem.WithCause(refused))
	}
	if err != nil {
		return "", nil, err
	}
	return issued.Text, t.key, nil
}
