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
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/losses"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/pilot"
	"github.com/i3-inidin/Mycelvion/services/k17-privacy/src/domain/requests"
)

// forPeople is the purpose with which people look after their data and that of others.
const forPeople = "audit"

// Rights asks K03 about the person behind the call; decision.Client does.
type Rights interface {
	// Require returns an error when K03 denies the action.
	Require(ctx context.Context, question decision.Question) error
}

// People knows who can be named in an area; identity.People does.
type People interface {
	// Check returns an error unless all of them are people of the area that K02 has not erased, or erased ones
	// about whom the database can lack something of the kinds in lost since a restore.
	Check(ctx context.Context, area wire.Area, lost []string, persons ...wire.Pseudonym) error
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
	{requests.ErrUnknown, "invalid.not_found", false},
	{requests.ErrOpen, "conflict.open", false},
	{requests.ErrHolder, "forbidden.holder", false},
	{requests.ErrConfirmed, "conflict.confirmed", false},
	{requests.ErrUnfit, "invalid.request", true},
	{requests.ErrPart, "invalid.holder", false},
	{requests.ErrState, "conflict.state", false},
	{requests.ErrHeld, "conflict.legal_hold", true},
	{requests.ErrNotTheirs, "forbidden.denied", false},
	{requests.ErrOver, "conflict.export_over", false},
	{requests.ErrPlace, "invalid.request", true},
	{pilot.ErrUnfit, "invalid.request", true},
	{losses.ErrNotCompared, "halted.comparison", true},
	{losses.ErrHolds, "halted.comparison", true},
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

// personally returns an error unless somebody calls for themselves and for data protection. Nobody asks
// K03 about the own requests of a person, so agents and other purposes have to stop here.
func personally(request *server.Request) error {
	if _, found := request.Call.Token.Agent(); found {
		return Catalogue.New("forbidden.denied", problem.WithCause(errors.New("an agent acts for the person")))
	}
	return purpose(request, forPeople)
}

// forHolders returns an error unless a component calls for the requests of people and nothing else.
func forHolders(request *server.Request) error { return purpose(request, privacy.Purpose) }

// purpose returns an error unless a call has the purpose.
func purpose(request *server.Request, wanted string) error {
	if request.Call.Purpose == wanted {
		return nil
	}
	return Catalogue.New("forbidden.denied",
		problem.WithCause(fmt.Errorf("the purpose is %s instead of %s", request.Call.Purpose, wanted)))
}
