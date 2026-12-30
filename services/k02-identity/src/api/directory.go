// Answers about principals: facts for decisions about people and services, and what was cut off (K02
// LLD 6.4; operations getFacts and listRevocations).

package api

import (
	"context"
	"net/http"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/tokens"
)

// factsAge is how long K03 may use facts without asking again (K03 LLD 4).
const factsAge = "max-age=10"

// People finds people by their pseudonym.
type People interface {
	// Get returns nil when there is no such person.
	Get(ctx context.Context, pseudonym wire.Pseudonym) (*directory.Person, error)
}

// Revocations reads what was cut off.
type Revocations interface {
	// Since returns the entries since a time, and until when they are complete.
	Since(ctx context.Context, since time.Time) ([]directory.CutOff, time.Time, error)
}

// Directory returns the handlers of the directory's operations.
func Directory(people People, services tokens.Services, revocations Revocations) server.Handlers {
	return server.Handlers{
		"getFacts": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			found, err := facts(ctx, people, services, request)
			if err != nil {
				return nil, err
			}
			return server.JSON(http.StatusOK, found).WithHeader("Cache-Control", factsAge), nil
		},
		"listRevocations": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			return listRevocations(ctx, revocations, request)
		},
	}
}

// principalFacts are the facts about a person or a service (Facts in the contract).
type principalFacts struct {
	Principal     wire.Pseudonym  `json:"principal"`
	Kind          string          `json:"kind"`
	State         directory.State `json:"state"`
	Areas         []wire.Area     `json:"areas"`
	Groups        []string        `json:"groups"`
	Manager       wire.Pseudonym  `json:"manager,omitzero"`
	RevokedBefore wire.Timestamp  `json:"revoked_before,omitzero"`
	AsOf          wire.Timestamp  `json:"as_of"`
}

// facts returns what is known about the principal of a request. Services are known by the
// configuration.
func facts(
	ctx context.Context, people People, services tokens.Services, request *server.Request,
) (*principalFacts, error) {
	if request.Query.Has("delegation") {
		return nil, Catalogue.New("unavailable.not_built", problem.WithDetail("facts about a delegation"))
	}
	principal := wire.Pseudonym(request.Path["principal"])
	if service, listed := services[principal]; listed {
		return &principalFacts{
			Principal: principal, Kind: "service", State: directory.Active, Areas: service.Areas, AsOf: wire.Now(),
		}, nil
	}
	person, err := people.Get(ctx, principal)
	if err != nil {
		return nil, err
	}
	if person == nil {
		return nil, Catalogue.New("invalid.not_found")
	}
	answer := &principalFacts{
		Principal: principal, Kind: "person", State: person.State,
		Areas: person.Areas, Groups: person.Groups, Manager: person.Manager, AsOf: wire.At(person.AsOf),
	}
	if !person.RevokedBefore.IsZero() {
		answer.RevokedBefore = wire.At(person.RevokedBefore)
	}
	return answer, nil
}

// revocation is an entry of the list (RevocationList in the contract).
type revocation struct {
	Kind          string         `json:"kind"`
	ID            string         `json:"id"`
	RevokedBefore wire.Timestamp `json:"revoked_before"`
}

// listRevocations answers listRevocations.
func listRevocations(
	ctx context.Context, revocations Revocations, request *server.Request,
) (*server.Answer, error) {
	since, err := wire.ParseTimestamp(request.Query.Get("since"))
	if err != nil {
		return nil, Catalogue.New("invalid.request", problem.WithDetail("since is not a time in UTC"))
	}
	cuts, until, err := revocations.Since(ctx, since.Time)
	if err != nil {
		return nil, err
	}
	entries := make([]revocation, len(cuts))
	for index, cut := range cuts {
		entries[index] = revocation{Kind: cut.Kind, ID: cut.ID, RevokedBefore: wire.At(cut.RevokedBefore)}
	}
	return server.JSON(http.StatusOK, map[string]any{"until": wire.At(until), "entries": entries}), nil
}
