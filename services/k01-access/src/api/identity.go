// The way through K01 to K02 (K01 LLD part 4, 5). K02 has no address outside, but browsers and the
// customer's IDM need a few of its operations.

package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
)

const (
	// identityCookie is the only cookie that K02 gets to see. The others open sessions of K01.
	identityCookie = "__Host-k02-sign-in"
	// identityWait bounds how long K02 may take: before it lets somebody in, it asks the IDM.
	identityWait = 20 * time.Second
)

// passedHeaders are the headers that K02 sends to browsers.
var passedHeaders = []string{"Location", "Set-Cookie", "Cache-Control"}

// IdentityProvider describes K02 for the calls that are passed on.
func IdentityProvider(address string) client.Provider {
	provider := tokens.Provider(address)
	provider.Contract, provider.Timeout = Identity, identityWait
	return provider
}

// passedOn returns the handlers for the operations of K02.
func passedOn(calls *client.Client) server.Handlers {
	through := func(ctx context.Context, request *server.Request) (*server.Answer, error) {
		return passOn(ctx, calls, request)
	}
	handlers := server.Handlers{}
	for _, operation := range Identity.Operations() {
		handlers[operation.ID] = through
	}
	return handlers
}

// passOn lets K02 answer a request. K02 gets the path, the query and its own cookie, and nothing else
// that the browser has sent: neither other headers nor the address of the device.
func passOn(ctx context.Context, calls *client.Client, request *server.Request) (*server.Answer, error) {
	input := client.Input{Path: request.Path, Query: request.Query, Header: http.Header{}}
	if cookie, err := request.Original.Cookie(identityCookie); err == nil {
		input.Header.Set("Cookie", cookie.String())
	}
	given, err := calls.Call(ctx, request.Operation.ID, input, nil)
	var refusal *client.Declared
	if errors.As(err, &refusal) {
		// The page of K02 says what the person can do, and it has the run for their administrator.
		return &server.Answer{Status: refusal.Status, Raw: refusal.Body, MediaType: textType}, nil
	}
	if err != nil {
		return nil, err
	}
	answer := &server.Answer{
		Status: given.Status, Raw: given.Body, MediaType: given.Header.Get("Content-Type"), Header: http.Header{},
	}
	for _, name := range passedHeaders {
		if values := given.Header.Values(name); len(values) > 0 {
			answer.Header[name] = values
		}
	}
	return answer, nil
}
