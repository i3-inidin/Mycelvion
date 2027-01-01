// What the answers about agents and delegations have in common: who asks, how a change is carried out, and how
// a refusal of the rules becomes an error of the contract.

package api

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/agents"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/delegations"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/refusal"
)

// standardPage is the number of items in a page when nobody asks for another one.
const standardPage = 100

// Changes carries out requests that change something.
type Changes interface {
	// Once runs the work of a request, everything of it or nothing. When the same request comes again,
	// it returns the first answer.
	Once(
		ctx context.Context, request *server.Request, work func(book delegations.Book) (*server.Answer, error),
	) (*server.Answer, error)
}

// person returns who is behind a request. Nothing about agents is decided or shown to an agent (I-22).
func person(request *server.Request) (agents.Person, error) {
	token := request.Call.Token
	if token == nil || !token.Subject.IsPerson() {
		return agents.Person{}, Catalogue.New("forbidden.denied", problem.WithDetail("only people may do this"))
	}
	if _, acting := token.Agent(); acting {
		return agents.Person{}, Catalogue.New("forbidden.denied", problem.WithDetail("no agent may do this"))
	}
	return agents.Person{ID: token.Subject, Area: token.Area}, nil
}

// reader returns the person behind a question, or nil when a component asks on its own account. K01 has a
// person behind every question.
func reader(request *server.Request) (*agents.Person, error) {
	if request.Call.Token != nil {
		by, err := person(request)
		return &by, err
	}
	if caller, _, _ := strings.Cut(request.Call.Caller, "-"); caller == "k01" {
		return nil, Catalogue.New("forbidden.denied", problem.WithDetail("k01 asks for a person"))
	}
	return nil, nil
}

// change carries out what a person wants, and answers with what the work returns.
func change[T any](
	ctx context.Context, changes Changes, request *server.Request, status int,
	work func(book delegations.Book, by agents.Person) (T, error),
) (*server.Answer, error) {
	by, err := person(request)
	if err != nil {
		return nil, err
	}
	answer, err := changes.Once(ctx, request, func(book delegations.Book) (*server.Answer, error) {
		made, err := work(book, by)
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

// decode reads the body of a request. The contract cannot rule out every value that the platform has no
// form for, such as a duration in months.
func decode(request *server.Request, into any) error {
	if err := request.Decode(into); err != nil {
		return Catalogue.New("invalid.request",
			problem.WithDetail("a value has a form that k02 does not take"), problem.WithCause(err))
	}
	return nil
}

// explain makes a problem of a refusal. Every other error stays as it is.
func explain(err error) error {
	var refused *refusal.Refusal
	var denial *refusal.Denial
	switch {
	case errors.As(err, &refused):
		return Catalogue.New(string(refused.Reason), problem.WithDetail(refused.Detail), problem.WithCause(refused))
	case errors.As(err, &denial):
		return Catalogue.New("forbidden.denied", problem.WithEvidence(denial.Evidence), problem.WithCause(denial))
	}
	return err
}

// pageSize returns how many items a page has. The contract has checked the number already.
func pageSize(query url.Values) (int, error) {
	if !query.Has("limit") {
		return standardPage, nil
	}
	return strconv.Atoi(query.Get("limit"))
}
