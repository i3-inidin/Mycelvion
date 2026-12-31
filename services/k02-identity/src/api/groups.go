// Who belongs to a group, for messages and tasks that go to all of them (K02 LLD 3.6; operation
// listGroupMembers).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/directory"
)

// membersPage is how many people come at once (contract k02.identity.v1).
const membersPage = 500

// askers are the units that learn who belongs to a group, each for its only purpose. The other units of
// their components have the outside before them and have no need for it.
var askers = map[string]string{"k01": "system.messages", "k07": "system.group-members"}

// Members finds the people of groups.
type Members interface {
	// Members returns active people of an area who are in one of the groups, by their pseudonyms and behind
	// a given one.
	Members(
		ctx context.Context, places []directory.Place, area wire.Area, after string, limit int,
	) ([]wire.Pseudonym, error)
}

// Groups returns the handler for the members of a group.
func Groups(roles directory.Roles, people Members) server.Handlers {
	return server.Handlers{
		"listGroupMembers": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			if purpose, may := askers[request.Call.Caller]; !may || request.Call.Purpose != purpose {
				return nil, Catalogue.New("forbidden.denied",
					problem.WithDetail(request.Call.Caller+" asks for "+request.Call.Purpose))
			}
			area, after := wire.Area(request.Query.Get("area")), request.Query.Get("after")
			places, role := roles.Behind(request.Path["group"], area)
			found, err := people.Members(ctx, places, area, after, membersPage+1)
			if err != nil {
				return nil, err
			}
			if len(found) == 0 && !role && after == "" {
				return nil, Catalogue.New("invalid.not_found")
			}
			return server.JSON(http.StatusOK, membersOf(found)), nil
		},
	}
}

// members is a page (listGroupMembers in the contract).
type members struct {
	Members []wire.Pseudonym `json:"members"`
	Next    wire.Pseudonym   `json:"next,omitzero"`
}

// membersOf returns the page of the people found, of whom there is one more if another page follows.
func membersOf(found []wire.Pseudonym) members {
	if len(found) <= membersPage {
		return members{Members: found}
	}
	return members{Members: found[:membersPage], Next: found[membersPage-1]}
}
