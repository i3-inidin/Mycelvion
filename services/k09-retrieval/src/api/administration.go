// The operations for sources and knowledge spaces (K09 LLD 2.4). K03 decides about each of them.

package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/administration"
)

const (
	// manage is the right to set up sources and knowledge spaces, and to look after the indexes.
	manage = "knowledge.manage"
	// decisions is how many resources K03 decides in one call.
	decisions = 1000
)

// Entries is where sources and knowledge spaces are kept.
type Entries interface {
	Read(ctx context.Context, work func(ctx context.Context) error) error
	Write(ctx context.Context, work func(ctx context.Context) error) error
	// Once carries out a request with an Idempotency-Key one time.
	Once(ctx context.Context, request *server.Request,
		work func(ctx context.Context) (*server.Answer, error)) (*server.Answer, error)

	Spaces(ctx context.Context, area wire.Area) ([]knowledge.Space, error)
	Sources(ctx context.Context, area wire.Area) ([]knowledge.Source, error)
	Syncs(ctx context.Context, area wire.Area) (map[wire.ID]knowledge.Sync, error)
}

// Rights asks K03 about the person behind the call.
type Rights interface {
	// Require returns an error when K03 denies the action.
	Require(ctx context.Context, question decision.Question) error
	DecideAll(ctx context.Context, action string, resources []decision.Resource) (decision.Batch, error)
}

// administrator answers the operations.
type administrator struct {
	entries Entries
	rights  Rights
	service *administration.Service
}

// Administration returns the handlers for sources, knowledge spaces and indexes.
func Administration(entries Entries, rights Rights, service *administration.Service) server.Handlers {
	made := &administrator{entries, rights, service}
	return server.Handlers{
		"listSources": made.listSources, "configureSource": made.configureSource, "changeSource": made.changeSource,
		"listSpaces": made.listSpaces, "configureSpace": made.configureSpace,
		"getIndexes": made.getIndexes, "repeatWork": made.repeatWork,
	}
}

// listSources returns the sources of the area that the person may set up.
func (a *administrator) listSources(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area := request.Call.Token.Area
	classes, err := a.service.Classes.Catalogue()
	if err != nil {
		return nil, err
	}
	var described []administration.Configured
	err = a.entries.Read(ctx, func(ctx context.Context) error {
		sources, err := a.entries.Sources(ctx, area)
		if err != nil {
			return err
		}
		syncs, err := a.entries.Syncs(ctx, area)
		for _, source := range sources {
			described = append(described, administration.Describe(source, syncs[source.ID], classes))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return visible(ctx, a.rights, described, func(source administration.Configured) decision.Resource {
		return scope(area, "source/"+string(source.ID))
	})
}

// configureSource sets up a source.
func (a *administrator) configureSource(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted administration.New
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	area, id := request.Call.Token.Area, wire.NewID()
	if err := a.require(ctx, area, "source/"+string(id)); err != nil {
		return nil, err
	}
	return a.entries.Once(ctx, request, func(ctx context.Context) (*server.Answer, error) {
		added, err := a.service.AddSource(ctx, area, id, wanted)
		return server.JSON(http.StatusCreated, added), err
	})
}

// changeSource changes, stops or starts a source.
func (a *administrator) changeSource(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wish administration.Wish
	if err := request.Decode(&wish); err != nil {
		return nil, err
	}
	area, id := request.Call.Token.Area, request.Path["source"]
	if err := a.require(ctx, area, "source/"+id); err != nil {
		return nil, err
	}
	var changed *administration.Configured
	err := a.entries.Write(ctx, func(ctx context.Context) (err error) {
		changed, err = a.service.ChangeSource(ctx, area, wire.ID(id), wish)
		return err
	})
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, changed), nil
}

// listSpaces returns the knowledge spaces of the area that the person may set up.
func (a *administrator) listSpaces(ctx context.Context, request *server.Request) (*server.Answer, error) {
	area := request.Call.Token.Area
	spaces, err := a.entries.Spaces(ctx, area)
	if err != nil {
		return nil, err
	}
	return visible(ctx, a.rights, spaces, func(space knowledge.Space) decision.Resource {
		return scope(area, "space/"+space.ID)
	})
}

// configureSpace creates or changes a knowledge space.
func (a *administrator) configureSpace(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted knowledge.Space
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	wanted.ID, wanted.Area, wanted.Evidence = request.Path["space"], request.Call.Token.Area, wire.EvidenceRef{}
	if err := a.require(ctx, wanted.Area, "space/"+wanted.ID); err != nil {
		return nil, err
	}
	var configured *knowledge.Space
	err := a.entries.Write(ctx, func(ctx context.Context) (err error) {
		configured, err = a.service.ConfigureSpace(ctx, wanted)
		return err
	})
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, configured), nil
}

// require returns an error unless the person may set up a source or space of the area, or look after the area.
func (a *administrator) require(ctx context.Context, area wire.Area, id string) error {
	return a.rights.Require(ctx, decision.Question{Action: manage, Resource: scope(area, id)})
}

// scope returns what K03 knows about a source or space that is set up, or about the area.
func scope(area wire.Area, id string) decision.Resource {
	return decision.Resource{Type: "KnowledgeScope", ID: id, Attributes: map[string]any{"area": area}}
}

// visible answers with those entries of a list that the person may set up. Somebody who may set up none
// of them is refused.
func visible[T any](
	ctx context.Context, rights Rights, entries []T, resource func(entry T) decision.Resource,
) (*server.Answer, error) {
	allowed := []T{}
	var proof wire.EvidenceRef
	for start := 0; start < len(entries); start += decisions {
		part := entries[start:min(start+decisions, len(entries))]
		resources := make([]decision.Resource, len(part))
		for index, entry := range part {
			resources[index] = resource(entry)
		}
		decided, err := rights.DecideAll(ctx, manage, resources)
		if err != nil {
			return nil, err
		}
		proof = decided.Evidence
		for index, entry := range part {
			if decided.Results[index] {
				allowed = append(allowed, entry)
			}
		}
	}
	if len(entries) > 0 && len(allowed) == 0 {
		return nil, Catalogue.New("forbidden.denied", problem.WithEvidence(proof),
			problem.WithCause(errors.New("k03 allows none of the entries")))
	}
	return server.JSON(http.StatusOK, allowed), nil
}
