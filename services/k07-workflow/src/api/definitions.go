// The operations on definitions (K07 LLD 2.1 and 3).

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/definition"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/library"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/refusal"
)

// Answers answers the contract k07.workflow.v1.
type Answers struct {
	library *library.Library
}

// New returns the answers.
func New(definitions *library.Library) *Answers {
	return &Answers{library: definitions}
}

// Handlers returns the operations that are built. Every other one answers that it is not built yet.
func (a *Answers) Handlers() server.Handlers {
	return server.Handlers{
		"listDefinitions": a.listDefinitions, "registerDefinition": a.registerDefinition,
	}
}

// listDefinitions answers with what the caller may start.
func (a *Answers) listDefinitions(ctx context.Context, request *server.Request) (*server.Answer, error) {
	offered, err := a.library.Offered(ctx, person(request.Call.Token))
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, offered), nil
}

// registerDefinition checks a definition and registers it in K04.
func (a *Answers) registerDefinition(ctx context.Context, request *server.Request) (*server.Answer, error) {
	made, err := a.library.Register(ctx, person(request.Call.Token), library.Order{
		Key: request.Header.Get("Idempotency-Key"), Risk: request.Query.Get("risk_class"), Text: request.Body,
	})
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusCreated, made), nil
}

// person returns who is behind a token.
func person(token *callctx.Token) library.Person {
	return library.Person{ID: token.Subject, Area: token.Area}
}

// explain makes a problem of a refusal. Every other error stays as it is.
func explain(err error) error {
	if wrong, is := errors.AsType[definition.Problems](err); is {
		err = refusal.New(refusal.InvalidDefinition, wrong.Error())
	}
	if refused, is := errors.AsType[*refusal.Refusal](err); is {
		return Catalogue.New(string(refused.Reason), problem.WithDetail(refused.Detail), problem.WithCause(refused))
	}
	return err
}
