// The operations about tests of agents, for K08 (K06 LLD 3.1).

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/cases"
	"github.com/i3-inidin/Mycelvion/services/k06-controller/src/domain/session"
)

// tests answers calls about tests.
type tests struct{ desk *cases.Desk }

// Tests returns the handlers for tests.
func Tests(desk *cases.Desk) server.Handlers {
	made := &tests{desk}
	return server.Handlers{"startTest": made.start, "getTest": made.get, "stopTest": made.stop}
}

// DuringHalt names the operations that a halt does not stop: they only look at what there is, or end it.
var DuringHalt = []string{"getTest", "stopTest"}

// start begins a test.
func (t *tests) start(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := forTests(request); err != nil {
		return nil, err
	}
	var order cases.Order
	if err := request.Decode(&order); err != nil {
		return nil, err
	}
	made, err := t.desk.Start(ctx, request.Header.Get("Idempotency-Key"), order)
	if err != nil {
		return nil, explain(err)
	}
	return t.shown(ctx, http.StatusCreated, made)
}

// get shows a test.
func (t *tests) get(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := forTests(request); err != nil {
		return nil, err
	}
	found, err := t.desk.Get(ctx, wire.ID(request.Path["test"]))
	if err != nil {
		return nil, explain(err)
	}
	return t.shown(ctx, http.StatusOK, found)
}

// shown answers with a test.
func (t *tests) shown(ctx context.Context, status int, test *session.Session) (*server.Answer, error) {
	shown, err := t.desk.Show(ctx, test)
	if err != nil {
		return nil, err
	}
	return server.JSON(status, shown), nil
}

// stop ends a test.
func (t *tests) stop(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := forTests(request); err != nil {
		return nil, err
	}
	if err := t.desk.Stop(ctx, wire.ID(request.Path["test"])); err != nil {
		return nil, explain(err)
	}
	return server.Empty(http.StatusAccepted), nil
}

// forTests refuses a call that is for something else than a test. The contract has let only K08 in.
func forTests(request *server.Request) error {
	if request.Call.Purpose != cases.Purpose {
		return Catalogue.New("forbidden.denied",
			problem.WithCause(errors.New("a test has the purpose "+cases.Purpose+", not "+request.Call.Purpose)))
	}
	return nil
}

// codes has the code for each error of the domain that is one of the caller, or of the moment.
var codes = []struct {
	is   error
	code string
}{
	{cases.ErrNotBuilt, "unavailable.not_built"},
	{session.ErrFull, "unavailable.overloaded"},
	{session.ErrOtherRequest, "conflict.idempotency"},
	{session.ErrUnknown, "invalid.not_found"},
}

// explain makes a problem of an error of the domain. Every other error stays as it is.
func explain(err error) error {
	if fault, is := errors.AsType[*cases.Fault](err); is {
		if first, known := problem.As(fault); known && first.HasReason(fault.Code) {
			return first
		}
		return Catalogue.New(fault.Code, problem.WithCause(fault))
	}
	if errors.Is(err, cases.ErrOrder) {
		// K08 has made the order, and its content is test data: it may know what is wrong.
		return Catalogue.New("invalid.request", problem.WithDetail(err.Error()), problem.WithCause(err))
	}
	for _, known := range codes {
		if errors.Is(err, known.is) {
			return Catalogue.New(known.code, problem.WithCause(err))
		}
	}
	return err
}
