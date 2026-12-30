// Operation issue: what K11 sends and what it gets back. Who has to agree, and in which order, is in the
// package issuing.

package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/issuing"
)

// Issuer issues tokens; issuing.Issuer does.
type Issuer interface {
	Issue(ctx context.Context, call callctx.Call, request issuing.Request) (issuing.Issued, error)
}

// Issuing returns the handler of the operation issue.
func Issuing(issuer Issuer) server.Handlers {
	return server.Handlers{"issue": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
		wanted, err := wish(request)
		if err != nil {
			return nil, err
		}
		issued, err := issuer.Issue(ctx, request.Call, wanted)
		if err != nil {
			return nil, refusal(err)
		}
		return server.JSON(http.StatusCreated, struct {
			Token    string           `json:"token"`
			ID       wire.ID          `json:"jti"`
			Expires  wire.Timestamp   `json:"expires"`
			Evidence wire.EvidenceRef `json:"evidence"`
		}{issued.Token, issued.Claims.ID, wire.At(issued.Claims.End()), issued.Evidence}), nil
	}}
}

// wish returns what K11 asks for.
func wish(request *server.Request) (issuing.Request, error) {
	var body struct {
		Decision string            `json:"decision"`
		Question decision.Question `json:"question"`
		Runtime  string            `json:"runtime_key"`
		RetryOf  *wire.EvidenceRef `json:"retry_of"`
	}
	if err := decode(request, &body); err != nil {
		return issuing.Request{}, err
	}
	content, err := wire.CanonicalJSON(request.Body)
	if err != nil {
		return issuing.Request{}, fmt.Errorf("compare a request for a token: %w", err)
	}
	return issuing.Request{
		Name: name(request), Content: wire.SHA256(content),
		Decision: body.Decision, Question: body.Question, Runtime: body.Runtime, RetryOf: body.RetryOf,
	}, nil
}

// name returns a hash of the idempotency key and of who used it, so that the key of one person never finds
// the token of another. No part of it can have the line break that keeps the parts apart.
func name(request *server.Request) wire.Hash {
	component, _, _ := strings.Cut(request.Call.Caller, "-")
	token := request.Call.Token
	return wire.SHA256([]byte(strings.Join([]string{
		component, string(token.Subject), string(token.Acting()), request.Header.Get("Idempotency-Key"),
	}, "\n")))
}
