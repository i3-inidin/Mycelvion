// Tests of when a call gets an access token.

package client_test

import (
	"context"
	"errors"
	"testing"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-jose-pq"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/servicetest"
)

// none is a source of tokens that has none. It counts who has asked.
type none struct{ asked int }

func (n *none) Token(context.Context, callctx.Call, string) (string, *jose.LocalSigner, error) {
	n.asked++
	return "", nil, errors.New("no token today")
}

// An operation that takes calls with and without a token gets one when somebody is behind the call, or when
// the component wants to show its own.
func TestWhoShowsAToken(t *testing.T) {
	installation := servicetest.New(t)
	for name, test := range map[string]struct {
		operation string
		token     *callctx.Token
		own       bool
		asked     int
	}{
		"nobody is behind the call":        {operation: "share"},
		"somebody is behind the call":      {operation: "share", token: &callctx.Token{}, asked: 1},
		"the component shows its own":      {operation: "share", own: true, asked: 1},
		"the operation takes none":         {operation: "read", own: true},
		"the operation takes nothing else": {operation: "delete", asked: 1},
	} {
		source := &none{}
		calls := installation.Client("k05", client.Provider{
			Workload: "k09", Address: "https://127.0.0.1:1", Contract: contract.MustLoad([]byte(testContract)),
		}, source)
		call := callctx.NewCall("answer-question")
		call.Token = test.token
		ctx, cancel := callctx.With(t.Context(), call)
		if _, err := calls.Call(ctx, test.operation, client.Input{OwnToken: test.own}, nil); err == nil {
			t.Errorf("%s: nobody listens there, but the call has worked", name)
		}
		cancel()
		if source.asked != test.asked {
			t.Errorf("%s: %d tokens", name, source.asked)
		}
	}
}
