// The operations for statements (K09 LLD 2.2).

package api

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/retrieval"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/statements"
)

// Requests carries out a request with an Idempotency-Key one time.
type Requests interface {
	Once(ctx context.Context, request *server.Request,
		work func(ctx context.Context) (*server.Answer, error)) (*server.Answer, error)
}

// author answers the operations.
type author struct {
	requests Requests
	service  *statements.Service
}

// Statements returns the handlers for statements.
func Statements(requests Requests, service *statements.Service) server.Handlers {
	made := &author{requests, service}
	return server.Handlers{"createStatement": made.createStatement, "reviewStatement": made.reviewStatement}
}

// createStatement adds a statement. The answer that is kept for a repeat has no text, because that would be
// in the clear; a repeat has the same text as the request before it.
func (a *author) createStatement(ctx context.Context, request *server.Request) (*server.Answer, error) {
	came := time.Now()
	by, err := authorOf(request.Call)
	if err != nil {
		return nil, err
	}
	var wanted statements.New
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	var made *retrieval.Statement
	answer, err := a.requests.Once(ctx, request, func(ctx context.Context) (_ *server.Answer, err error) {
		if made, err = a.service.Create(ctx, by, wanted); err != nil {
			return nil, err
		}
		return server.JSON(http.StatusCreated, made), nil
	})
	if err != nil {
		return nil, a.service.Readings.Late(ctx, came, err)
	}
	if made == nil {
		if err := json.Unmarshal(answer.Raw, &made); err != nil {
			return nil, fmt.Errorf("the answer that was kept: %w", err)
		}
	}
	whole := *made
	whole.Text = wanted.Text
	return server.JSON(http.StatusCreated, whole), nil
}

// reviewStatement carries out the decision of a second person.
func (a *author) reviewStatement(ctx context.Context, request *server.Request) (*server.Answer, error) {
	came := time.Now()
	if _, acts := request.Call.Token.Agent(); acts {
		return nil, denied("only people review statements")
	}
	by, err := authorOf(request.Call)
	if err != nil {
		return nil, err
	}
	var wanted statements.Decision
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	reviewed, err := a.service.Review(ctx, by, wire.ID(request.Path["statement"]), wanted)
	if err != nil {
		return nil, a.service.Readings.Late(ctx, came, err)
	}
	return server.JSON(http.StatusOK, reviewed), nil
}

// authorOf returns what the token of a person lets them write. Whoever writes about the knowledge also
// reads it. For an agent K09 would have to consume the step of its task plan, which is not built yet.
func authorOf(call callctx.Call) (statements.Author, error) {
	if _, acts := call.Token.Agent(); acts {
		return statements.Author{}, Catalogue.New("unavailable.not_built", problem.WithDetail("statements of agents"))
	}
	reader, err := readerOf(call)
	if err != nil {
		return statements.Author{}, err
	}
	spaces, err := spacesOf(call.Token, writing)
	return statements.Author{Reader: reader, Person: call.Token.Subject, Writes: spaces}, err
}
