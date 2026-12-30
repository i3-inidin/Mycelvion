// What the operations have in common: reading a request, the rights of the people who act, and refusing.

package api

import (
	"context"
	"errors"
	"fmt"

	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/holds"
)

// Rights asks K03 about the person behind the call; decision.Client does.
type Rights interface {
	// Require returns an error when K03 denies the action.
	Require(ctx context.Context, question decision.Question) error
}

// People knows who can be named in an area; identity.People does.
type People interface {
	// Check returns an error unless all of them are people of the area that K02 has not erased.
	Check(ctx context.Context, area wire.Area, persons ...wire.Pseudonym) error
}

// refusals has the errors of the contract for what the domain refuses. A caller learns why only where
// the request itself is wrong; everything else is in the log.
var refusals = []struct {
	cause error
	code  string
	told  bool
}{
	{holds.ErrUnknown, "invalid.not_found", false},
	{holds.ErrState, "conflict.state", false},
	{holds.ErrSecondPerson, "forbidden.second_person", false},
	{holds.ErrReview, "invalid.request", true},
}

// refusal returns the error of the contract for an error of the domain, and any other as it is.
func refusal(err error) error {
	for _, each := range refusals {
		if !errors.Is(err, each.cause) {
			continue
		}
		if each.told {
			return Catalogue.New(each.code, problem.WithDetail(err.Error()), problem.WithCause(err))
		}
		return Catalogue.New(each.code, problem.WithCause(err))
	}
	return err
}

// read reads a body. The contract has checked it; a value can be one that cannot be read all the same,
// e.g. a day that does not exist.
func read(request *server.Request, into any) error {
	if err := request.Decode(into); err != nil {
		return Catalogue.New("invalid.request",
			problem.WithDetail("a value in the body cannot be read"), problem.WithCause(err))
	}
	return nil
}

// require returns an error unless K03 allows an action on the data protection of the area of the caller.
func require(ctx context.Context, rights Rights, request *server.Request, action string) error {
	area := request.Call.Token.Area
	return rights.Require(ctx, decision.Question{Action: action, Resource: decision.Resource{
		Type: "PrivacyScope", ID: string(area), Attributes: map[string]any{"area": area},
	}})
}

// forHolders returns an error unless a component calls for the requests of people and nothing else.
func forHolders(request *server.Request) error {
	if request.Call.Purpose == privacy.Purpose {
		return nil
	}
	return Catalogue.New("forbidden.denied",
		problem.WithCause(fmt.Errorf("the purpose is %s instead of %s", request.Call.Purpose, privacy.Purpose)))
}
