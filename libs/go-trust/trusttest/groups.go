// The groups of the stand-in for K02: who belongs to one, for messages that go to all of them.

package trusttest

import (
	"context"
	"net/http"
	"slices"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
)

// groupPage is how many members come at once. It is small, so that a test needs few people for two pages.
const groupPage = 2

// groupIn is a group, or a role, as far as it holds in an area.
type groupIn struct {
	name string
	area wire.Area
}

// Group says who belongs to a group in an area. A group that no test has named is not found.
func (i *Issuer) Group(name string, area wire.Area, members ...wire.Pseudonym) {
	i.mu.Lock()
	defer i.mu.Unlock()
	sorted := slices.Clone(members)
	slices.Sort(sorted)
	i.groups[groupIn{name, area}] = sorted
}

// listGroupMembers answers as K02 does: only two units, each for its purpose (K02 LLD 3.6).
func (i *Issuer) listGroupMembers(_ context.Context, request *server.Request) (*server.Answer, error) {
	purposes := map[string]string{"k01": "system.messages", "k07": "system.group-members"}
	if purpose, may := purposes[request.Call.Caller]; !may || purpose != request.Call.Purpose {
		return nil, i.catalogue.New("forbidden.denied")
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.failure != "" {
		return nil, i.catalogue.New("halted.provider")
	}
	members, known := i.groups[groupIn{request.Path["group"], wire.Area(request.Query.Get("area"))}]
	if !known {
		return nil, i.catalogue.New("invalid.not_found")
	}
	after := wire.Pseudonym(request.Query.Get("after"))
	left := []wire.Pseudonym{}
	for _, each := range members {
		if each > after {
			left = append(left, each)
		}
	}
	page := map[string]any{"members": left}
	if len(left) > groupPage {
		page["members"], page["next"] = left[:groupPage], left[groupPage-1]
	}
	return server.JSON(http.StatusOK, page), nil
}
