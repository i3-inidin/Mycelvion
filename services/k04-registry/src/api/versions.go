// The operations on versions (K04 LLD 2.1 and 2.2).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// standardVersions is the number of versions in a page when nobody asks for another one.
const standardVersions = 10

// registerVersion adds a version to an entry.
func (a *Answers) registerVersion(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted registry.NewVersion
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	return a.change(ctx, request, http.StatusCreated, func(book registry.Book, by registry.Person) (any, error) {
		return a.registry.AddVersion(ctx, book, by, wire.ID(request.Path["entry"]), wanted)
	})
}

// listVersions answers with a page of the versions of an entry.
func (a *Answers) listVersions(ctx context.Context, request *server.Request) (*server.Answer, error) {
	limit, err := pageSize(request.Query, standardVersions)
	if err != nil {
		return nil, err
	}
	after := registry.AboveAll
	if request.Query.Has("after") {
		if after, err = registry.ParseNumber(request.Query.Get("after")); err != nil {
			return nil, err
		}
	}
	by := person(request.Call.Token)
	found, err := a.registry.Versions(ctx, by, wire.ID(request.Path["entry"]), after, limit)
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}

// getVersion answers with one version.
func (a *Answers) getVersion(ctx context.Context, request *server.Request) (*server.Answer, error) {
	by, err := a.reader(ctx, request)
	if err != nil {
		return nil, err
	}
	number, err := registry.ParseNumber(request.Path["version"])
	if err != nil {
		return nil, err
	}
	found, err := a.registry.Version(ctx, by, wire.ID(request.Path["entry"]), number)
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}
