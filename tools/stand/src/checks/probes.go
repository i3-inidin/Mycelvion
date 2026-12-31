// What people and components do again and again while parts of the platform are away.

package checks

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/tools/stand/src/containers"
)

// The probes by their names.
const (
	// asking is somebody who has signed in and a token, and asks K10 for its providers of models. K10 asks K03,
	// and K03 writes its decision into the evidence chain.
	asking = "question"
	// changing is K01, which gets a new token for them from K02.
	changing = "token"
	// signing is somebody else who signs in.
	signing = "sign-in"
	// wrapping is K17, which gets a new data key from K18.
	wrapping = "data key"
)

// probe is a call that is made again and again.
type probe struct {
	name  string
	pause time.Duration
	// asks names the containers that the call itself asks.
	asks []string
	ask  func(ctx context.Context) error
	// proof is what an entry of the writer says about every call that got what it asked for. Without a
	// writer there is no entry of the call.
	writer, proof string
}

// given is a token that a component has already. It implements client.Tokens.
type given struct {
	text string
	key  *jose.LocalSigner
}

// Token implements client.Tokens.
func (g given) Token(context.Context, callctx.Call, string) (string, *jose.LocalSigner, error) {
	return g.text, g.key, nil
}

// probes prepares all probes. The person of the first two signs in, and K01 gets a token for K10.
func (c callers) probes(ctx context.Context) ([]*series, error) {
	ctx, end := callctx.With(ctx, callctx.NewCall("operations"))
	defer end()
	who, err := c.signIn(ctx, "model-admins-1")
	if err != nil {
		return nil, err
	}
	text, key, err := who.Token(ctx, callctx.Call{}, "k10")
	if err != nil {
		return nil, fmt.Errorf("a token for K10: %w", err)
	}
	models, modelsErr := c.client(ctx, entrance, catalogueContract, given{text, key})
	vault, vaultErr := c.client(ctx, "k17", keyContract, nil)
	if err := errors.Join(modelsErr, vaultErr); err != nil {
		return nil, err
	}
	return []*series{
		{probe: question(models, who)}, {probe: change(who)}, {probe: c.arrival()}, {probe: wrap(vault)},
	}, nil
}

// question asks K10 for its providers of models.
func question(models *client.Client, who *person) probe {
	return probe{
		name: asking, pause: 200 * time.Millisecond, asks: []string{"k10"},
		writer: "k03", proof: "f.access model.manage allowed",
		ask: func(ctx context.Context) error {
			ctx, end := who.behind(ctx)
			defer end()
			_, err := models.Call(ctx, "listProviders", client.Input{}, nil)
			return err
		},
	}
}

// change gets a new token for K10.
func change(who *person) probe {
	return probe{
		name: changing, pause: 500 * time.Millisecond, asks: []string{"k02"},
		writer: "k02", proof: "k02.token.exchange token_exchange k10 issued",
		ask: func(ctx context.Context) error {
			_, _, err := who.Token(ctx, callctx.Call{}, "k10")
			return err
		},
	}
}

// arrival signs somebody in.
func (c callers) arrival() probe {
	return probe{
		name: signing, pause: 2 * time.Second, asks: []string{"k01", "k02", containers.Provider},
		writer: "k02", proof: "k02.sign-in success",
		ask: func(ctx context.Context) error {
			_, err := c.signIn(ctx, "staff-1")
			return err
		},
	}
}

// wrap gets a new data key.
func wrap(vault *client.Client) probe {
	return probe{
		name: wrapping, pause: 500 * time.Millisecond, asks: []string{"k18"},
		ask: func(ctx context.Context) error {
			_, err := vault.Call(ctx, "wrap", client.Input{Body: map[string]string{"purpose": "k17.data"}}, nil)
			return err
		},
	}
}

// proven checks that the evidence chain has an entry for every call of a series that got what it asked for
// (I-03).
func (c callers) proven(ctx context.Context, of *series) error {
	if of.writer == "" {
		return nil
	}
	calls, err := c.client(ctx, of.writer, evidenceContract, nil)
	if err != nil {
		return err
	}
	entries, err := entriesOf(ctx, calls, of.run)
	if err != nil {
		return fmt.Errorf("%s reads its entries: %w", of.writer, err)
	}
	entries = slices.DeleteFunc(entries, func(each entry) bool { return each.String() != of.proof })
	if got := of.given(); len(entries) < got {
		return fmt.Errorf("%d calls got what they asked for, but there are only %d entries of it", got, len(entries))
	}
	return nil
}

// once shows every answer as it is: without the header that says when to ask again, a client does not
// ask a second time by itself.
type once struct{ http.RoundTripper }

// RoundTrip implements http.RoundTripper.
func (o once) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := o.RoundTripper.RoundTrip(request)
	if err == nil {
		response.Header.Del("Retry-After")
	}
	return response, err
}
