// What the answers to all operations have in common: who asks, how a change is carried out, and how a
// refusal of the registry becomes an error of the contract.

package api

import (
	"context"
	"errors"
	"net/url"
	"strconv"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// Changes carries out requests that change the registry.
type Changes interface {
	// Once runs the work of a request, everything of it or nothing. When the same request comes again,
	// it returns the first answer.
	Once(
		ctx context.Context, request *server.Request, work func(book registry.Book) (*server.Answer, error),
	) (*server.Answer, error)
}

// Answers answers the contract k04.registry.v1.
type Answers struct {
	registry *registry.Registry
	changes  Changes
	current  func(ctx context.Context) error
}

// New returns the answers. Current returns an error as long as the unit does not know what K02 has cut
// off: such a unit does not know the state of the platform (K04 LLD 3.1).
func New(rules *registry.Registry, changes Changes, current func(ctx context.Context) error) *Answers {
	return &Answers{registry: rules, changes: changes, current: current}
}

// Handlers returns the operations that are built.
func (a *Answers) Handlers() server.Handlers {
	return server.Handlers{
		"listEntries": a.listEntries, "registerEntry": a.registerEntry,
		"getEntry": a.getEntry, "changeEntry": a.changeEntry,
		"listVersions": a.listVersions, "registerVersion": a.registerVersion, "getVersion": a.getVersion,
		"listAdmissions": a.listAdmissions, "requestAdmission": a.requestAdmission,
		"getAdmission": a.getAdmission, "decideAdmission": a.decideAdmission,
		"changeAdmissionState": a.changeAdmissionState, "checkAdmission": a.checkAdmission,
	}
}

// reader returns for whom a request reads: a person, or nil for a component on its own account. The
// token of a person was checked against what K02 has cut off; a component has none, so the unit has to
// look whether it knows that at all.
func (a *Answers) reader(ctx context.Context, request *server.Request) (*registry.Person, error) {
	if request.Call.Token == nil {
		return nil, a.current(ctx)
	}
	by := person(request.Call.Token)
	return &by, nil
}

// person returns who is behind a token.
func person(token *callctx.Token) registry.Person {
	return registry.Person{ID: token.Subject, Area: token.Area}
}

// change carries out a request of a person and answers with what the work returns.
func (a *Answers) change(
	ctx context.Context, request *server.Request, status int,
	work func(book registry.Book, by registry.Person) (any, error),
) (*server.Answer, error) {
	answer, err := a.changes.Once(ctx, request, func(book registry.Book) (*server.Answer, error) {
		made, err := work(book, person(request.Call.Token))
		if err != nil {
			return nil, err
		}
		return server.JSON(status, made), nil
	})
	if err != nil {
		return nil, explain(err)
	}
	return answer, nil
}

// explain makes a problem of a refusal. Every other error stays as it is.
func explain(err error) error {
	var refusal *registry.Refusal
	var denial *registry.Denial
	switch {
	case errors.As(err, &refusal):
		return Catalogue.New(string(refusal.Reason), problem.WithDetail(refusal.Detail), problem.WithCause(refusal))
	case errors.As(err, &denial):
		return Catalogue.New("forbidden.denied", problem.WithEvidence(denial.Evidence), problem.WithCause(denial))
	}
	return err
}

// pageSize returns how many items a page has. The contract has checked the number already.
func pageSize(query url.Values, standard int) (int, error) {
	if !query.Has("limit") {
		return standard, nil
	}
	return strconv.Atoi(query.Get("limit"))
}
