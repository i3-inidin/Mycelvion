// The operations on entries (K04 LLD 2 and 3.4).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// standardPage is the number of entries in a page when nobody asks for another one.
const standardPage = 100

// listEntries answers with a page of entries.
func (a *Answers) listEntries(ctx context.Context, request *server.Request) (*server.Answer, error) {
	by, err := a.reader(ctx, request)
	if err != nil {
		return nil, err
	}
	query := request.Query
	limit, err := pageSize(query, standardPage)
	if err != nil {
		return nil, err
	}
	filter := registry.Filter{
		Kind: registry.Kind(query.Get("kind")), Subject: query.Get("subject"),
		Owner: wire.Pseudonym(query.Get("owner")), After: wire.ID(query.Get("after")), Limit: limit,
	}
	if query.Has("area") {
		filter.Areas = []wire.Area{wire.Area(query.Get("area"))}
	}
	found, err := a.registry.Entries(ctx, by, filter)
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}

// getEntry answers with one entry.
func (a *Answers) getEntry(ctx context.Context, request *server.Request) (*server.Answer, error) {
	by, err := a.reader(ctx, request)
	if err != nil {
		return nil, err
	}
	found, err := a.registry.Entry(ctx, by, wire.ID(request.Path["entry"]))
	if err != nil {
		return nil, explain(err)
	}
	return server.JSON(http.StatusOK, found), nil
}

// registerEntry adds an entry.
func (a *Answers) registerEntry(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted registry.NewEntry
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	return a.change(ctx, request, http.StatusCreated, func(book registry.Book, by registry.Person) (any, error) {
		return a.registry.Register(ctx, book, by, wanted)
	})
}

// changeEntry changes or retires an entry.
func (a *Answers) changeEntry(ctx context.Context, request *server.Request) (*server.Answer, error) {
	var wanted registry.EntryChange
	if err := request.Decode(&wanted); err != nil {
		return nil, err
	}
	return a.change(ctx, request, http.StatusOK, func(book registry.Book, by registry.Person) (any, error) {
		return a.registry.Change(ctx, book, by, wire.ID(request.Path["entry"]), wanted)
	})
}
