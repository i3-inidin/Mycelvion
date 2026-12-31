// Package identity asks K02 what it knows about people and services, and hears from it when that
// changes (K03 LLD 8; contracts k02.identity.v1 and k02.events.v1).
package identity

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/client"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k03-decision/src/domain/facts"
)

// timeout bounds one question to K02. Everybody who waits for the answer halts then.
const timeout = 2 * time.Second

// Provider describes K02 for the client that asks for facts.
func Provider(address string) client.Provider {
	provider := tokens.Provider(address)
	provider.Timeout = timeout
	return provider
}

// Facts asks K02 about people and services.
type Facts struct {
	calls     *client.Client
	catalogue *problem.Catalogue
}

// NewFacts returns a source of facts. The client is one for Provider, the catalogue that of K03.
func NewFacts(calls *client.Client, catalogue *problem.Catalogue) *Facts {
	return &Facts{calls, catalogue}
}

// known is what K02 says about a principal or an agent (Facts in its contract).
type known struct {
	Principal     wire.Pseudonym `json:"principal"`
	Kind          string         `json:"kind"`
	State         string         `json:"state"`
	Areas         []string       `json:"areas"`
	Groups        []string       `json:"groups"`
	Roles         []facts.Role   `json:"roles"`
	Manager       wire.Pseudonym `json:"manager"`
	RevokedBefore wire.Timestamp `json:"revoked_before"`
	Account       facts.Account  `json:"account"`
	Agent         agent          `json:"agent"`
	// What follows was asked for, and is missing when it does not belong to the principal.
	Runtime    *facts.Runtime    `json:"runtime"`
	Delegation *facts.Delegation `json:"delegation"`
	Step       *step             `json:"step"`
	Requester  *facts.Requester  `json:"requester"`
}

// About is a facts.Source.
func (f *Facts) About(ctx context.Context, id wire.Pseudonym) (*facts.Principal, error) {
	found, err := f.ask(ctx, id, nil)
	if found == nil || err != nil {
		return nil, err
	}
	return &facts.Principal{
		ID: id, State: found.State, Areas: found.Areas, Groups: found.Groups, Roles: found.Roles,
		Manager: found.Manager, RevokedBefore: found.RevokedBefore.Time, Account: found.Account,
	}, nil
}

// ask returns nil when K02 does not know the principal. K03 asks on its own account in the run of the
// question. Others may wait for the same answer, so the deadline of the call that asked first does not
// count.
func (f *Facts) ask(ctx context.Context, id wire.Pseudonym, named url.Values) (*known, error) {
	call, _ := callctx.From(ctx)
	call.Token, call.Deadline = nil, time.Time{}
	ctx, cancel := callctx.With(ctx, call)
	defer cancel()
	var found known
	input := client.Input{Path: map[string]string{"principal": string(id)}, Query: named}
	_, err := f.calls.Call(ctx, "getFacts", input, &found)
	if received, answered := client.Received(err); answered && received.HasReason("invalid.not_found") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if found.Principal != id || found.Kind != kindOf(id) {
		return nil, f.catalogue.New("internal.bad_response",
			problem.WithCause(fmt.Errorf("k02 answered about %s %s instead of %s", found.Kind, found.Principal, id)))
	}
	return &found, nil
}

// kindOf returns what K02 calls a principal with such a pseudonym.
func kindOf(id wire.Pseudonym) string {
	switch {
	case id.IsPerson():
		return "person"
	case id.IsAgent():
		return "agent"
	case id.IsServiceAccount():
		return "service_account"
	}
	return "service"
}
