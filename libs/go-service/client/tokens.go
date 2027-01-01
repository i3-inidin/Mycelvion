// The access tokens of calls.

package client

import (
	"context"
	"fmt"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
)

// Tokens returns an access token for a provider when a person or an agent is behind a call, with
// the key the token is bound to.
type Tokens interface {
	Token(ctx context.Context, call callctx.Call, audience string) (string, *jose.LocalSigner, error)
}

// authorize adds a token when the operation needs one. If it only takes one, a person or agent has to be
// behind the call, or the caller wants to show its own.
func (c *Client) authorize(
	ctx context.Context, request *http.Request, operation *contract.Operation, call callctx.Call,
	own bool,
) error {
	class := operation.Callers()
	needed := class == contract.PersonOrAgent || (class == contract.ComponentOrPerson && (own || call.Token != nil))
	if !needed {
		return nil
	}
	if c.tokens == nil {
		return c.catalogue.New("internal.unexpected",
			problem.WithCause(fmt.Errorf("%s needs an access token, but there is no source of tokens", operation.ID)))
	}
	token, key, err := c.tokens.Token(ctx, call, c.provider.Contract.Component())
	if err != nil {
		return c.catalogue.From(err)
	}
	if err := callctx.Authorize(ctx, request, token, key); err != nil {
		return c.catalogue.New("internal.unexpected", problem.WithCause(err))
	}
	return nil
}
