// The operations on agents and their reviews (K02 LLD part 5, 4).

package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
)

// agentAnswers answers the operations on agents.
type agentAnswers struct {
	known   *agents.Agents
	changes Changes
}

// Agents returns the handlers of the operations on agents.
func Agents(known *agents.Agents, changes Changes) server.Handlers {
	own := &agentAnswers{known: known, changes: changes}
	return server.Handlers{
		"listAgents": own.list, "createAgent": own.create, "getAgent": own.get, "changeAgent": own.change,
		"recordReview": own.review,
	}
}

// list answers with a page of the agents that a person may see.
func (a *agentAnswers) list(ctx context.Context, request *server.Request) (*server.Answer, error) {
	by, err := person(request)
	if err != nil {
		return nil, err
	}
	limit, err := pageSize(request.Query)
	if err != nil {
		return nil, err
	}
	found, err := a.known.List(ctx, by, agents.Filter{
		State: agents.State(request.Query.Get("state")), After: wire.Pseudonym(request.Query.Get("after")),
		Limit: limit,
	})
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}

// get answers with one agent, if the person behind the call may see it. K06 and K21 ask on their own
// account; K01 has a person behind every question.
func (a *agentAnswers) get(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var by *agents.Person
	if request.Call.Token != nil {
		reader, err := person(request)
		if err != nil {
			return nil, err
		}
		by = &reader
	} else if caller, _, _ := strings.Cut(request.Call.Caller, "-"); caller == "k01" {
		return nil, Catalogue.New("forbidden.denied", problem.WithDetail("k01 asks for a person"))
	}
	found, err := a.known.Agent(ctx, by, wire.Pseudonym(request.Path["agent"]))
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}

// create adds a draft.
func (a *agentAnswers) create(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted agents.Terms
	if err := decode(request, &wanted); err != nil {
		return nil, err
	}
	return change(ctx, a.changes, request, http.StatusCreated,
		func(book agents.Book, by agents.Person) (agents.Definition, error) {
			return a.known.Create(ctx, book, by, wanted)
		})
}

// change changes an agent of which the person has seen the current revision.
func (a *agentAnswers) change(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted agents.Change
	if err := decode(request, &wanted); err != nil {
		return nil, err
	}
	revision, err := strconv.ParseInt(strings.Trim(request.Header.Get("If-Match"), `"`), 10, 64)
	if err != nil {
		return nil, Catalogue.New("invalid.request", problem.WithDetail("If-Match is no revision"))
	}
	basis := agents.Basis{Agent: wire.Pseudonym(request.Path["agent"]), Revision: revision}
	return change(ctx, a.changes, request, http.StatusOK,
		func(book agents.Book, by agents.Person) (agents.Definition, error) {
			return a.known.Change(ctx, book, by, basis, wanted)
		})
}

// review records what a person has found about an agent.
func (a *agentAnswers) review(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var found agents.Finding
	if err := decode(request, &found); err != nil {
		return nil, err
	}
	return change(ctx, a.changes, request, http.StatusCreated,
		func(book agents.Book, by agents.Person) (agents.Review, error) {
			return a.known.Review(ctx, book, by, wire.Pseudonym(request.Path["agent"]), found)
		})
}
