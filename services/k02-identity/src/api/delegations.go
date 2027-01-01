// The operations on delegations (K02 LLD part 5, 2).

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
)

// sessionPurpose is why K06 and K07 read a delegation without a person.
const sessionPurpose = "system.agent-sessions"

// delegationAnswers answers the operations on delegations.
type delegationAnswers struct {
	known   *delegations.Delegations
	changes Changes
}

// Delegations returns the handlers of the operations on delegations.
func Delegations(known *delegations.Delegations, changes Changes) server.Handlers {
	own := &delegationAnswers{known: known, changes: changes}
	return server.Handlers{
		"listDelegations": own.list, "createDelegation": own.create, "getDelegation": own.get,
		"revokeDelegation": own.revoke,
	}
}

// list answers with a page of the delegations that a person may see.
func (d *delegationAnswers) list(ctx context.Context, request *server.Request) (*server.Answer, error) {
	by, err := person(request)
	if err != nil {
		return nil, err
	}
	limit, err := pageSize(request.Query)
	if err != nil {
		return nil, err
	}
	found, err := d.known.List(ctx, by, delegations.Filter{
		Delegator: wire.Pseudonym(request.Query.Get("delegator")), Agent: wire.Pseudonym(request.Query.Get("agent")),
		Open: request.Query.Get("active") != "false", After: wire.ID(request.Query.Get("after")), Limit: limit,
	})
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}

// get answers with one delegation, if the person behind the call may see it. K06 and K07 ask on their own
// account when they run a session on it.
func (d *delegationAnswers) get(ctx context.Context, request *server.Request) (*server.Answer, error) {
	by, err := reader(request)
	if err != nil {
		return nil, err
	}
	if by == nil && request.Call.Purpose != sessionPurpose {
		return nil, Catalogue.New("forbidden.denied",
			problem.WithDetail(request.Call.Caller+" asks for "+request.Call.Purpose))
	}
	found, err := d.known.Delegation(ctx, by, wire.ID(request.Path["delegation"]))
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}

// create lets an agent act for the person behind the call.
func (d *delegationAnswers) create(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted delegations.Terms
	if err := decode(request, &wanted); err != nil {
		return nil, err
	}
	return change(ctx, d.changes, request, http.StatusCreated,
		func(book delegations.Book, by agents.Person) (delegations.Delegation, error) {
			signedIn := time.Unix(request.Call.Token.AuthTime, 0)
			return d.known.Create(ctx, book, by, signedIn, wanted)
		})
}

// revoke ends a delegation. A repeat finds that it has ended already, so it needs no key.
func (d *delegationAnswers) revoke(ctx context.Context, request *server.Request) (*server.Answer, error) {
	by, err := person(request)
	if err != nil {
		return nil, err
	}
	answer, err := d.changes.Once(ctx, request, func(book delegations.Book) (*server.Answer, error) {
		id, role := wire.ID(request.Path["delegation"]), delegations.End(request.Query.Get("reason"))
		return server.Empty(http.StatusNoContent), d.known.Revoke(ctx, book, by, id, role)
	})
	if err != nil {
		return nil, explain(err)
	}
	return answer, nil
}
