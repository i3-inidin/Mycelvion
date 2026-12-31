// A person at K01 who asks one unit after the other.

package checks

import (
	"context"
	"fmt"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// user is a person at K01 who asks one unit.
type user struct {
	*person
	calls *client.Client
}

// user lets a person sign in who then asks the unit of a contract.
func (c callers) user(ctx context.Context, name, provided string) (*user, error) {
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	who, err := c.signIn(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return c.at(ctx, who, provided)
}

// at returns the same person at the unit of a contract.
func (c callers) at(ctx context.Context, who *person, provided string) (*user, error) {
	calls, err := c.client(ctx, entrance, provided, who)
	return &user{who, calls}, err
}

// call asks the unit for the person, in a run of its own.
func (u *user) call(ctx context.Context, purpose, operation string, input client.Input, answer any) error {
	ctx, end := callctx.With(ctx, callctx.NewCall(purpose))
	defer end()
	ctx, end = u.behind(ctx)
	defer end()
	if _, err := u.calls.Call(ctx, operation, input, answer); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}

// single is a request that a unit carries out only one time.
func single(body any) client.Input {
	return client.Input{Header: http.Header{"Idempotency-Key": {string(wire.NewID())}}, Body: body}
}
