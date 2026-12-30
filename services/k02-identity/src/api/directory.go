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

// Facts is where the facts about a principal come from: people from the directory, their roles and the
// services from the configuration.
type Facts struct {
	People   People
	Roles    directory.Roles
	Services tokens.Services
}

// Directory returns the handlers of the directory's operations.
func Directory(facts Facts, revocations Revocations) server.Handlers {
	return server.Handlers{
		"getFacts": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			found, err := facts.about(ctx, request)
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
	Roles         []roleInArea    `json:"roles,omitzero"`
	Manager       wire.Pseudonym  `json:"manager,omitzero"`
	RevokedBefore wire.Timestamp  `json:"revoked_before,omitzero"`
	AsOf          wire.Timestamp  `json:"as_of"`
}

// roleInArea is a role of a person and an area in which it holds.
type roleInArea struct {
	Role string    `json:"role"`
	Area wire.Area `json:"area"`
}

// notBuilt are the parts of the facts that come with agents. Leaving one out would say that it does not
// belong to the principal.
var notBuilt = []string{"delegation", "step", "runtime", "requester"}

// about returns what is known about the principal of a request.
func (f Facts) about(ctx context.Context, request *server.Request) (*principalFacts, error) {
	for _, part := range notBuilt {
		if request.Query.Has(part) {
			return nil, Catalogue.New("unavailable.not_built", problem.WithDetail("facts about a "+part))
		}
	}
	principal := wire.Pseudonym(request.Path["principal"])
	if service, listed := f.Services[principal]; listed {
		return &principalFacts{
			Principal: principal, Kind: "service", State: directory.Active, Areas: service.Areas, AsOf: wire.Now(),
		}, nil
	}
	person, err := f.People.Get(ctx, principal)
	if err != nil {
		return nil, err
	}
	if person == nil {
		return nil, Catalogue.New("invalid.not_found")
	}
	roles, groups := f.Roles.Of(person)
	answer := &principalFacts{
		Principal: principal, Kind: "person", State: person.State,
		Areas: person.Areas, Groups: groups, Manager: person.Manager, AsOf: wire.At(person.AsOf),
	}
	for _, role := range roles {
		answer.Roles = append(answer.Roles, roleInArea{Role: role.Name, Area: role.Area})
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
