// The operations on revalidations (K08 LLD 6).

package api

import (
	"context"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/revalidations"
)

// listRevalidations answers with a page of the agents that have to be tested again.
func (a *Answers) listRevalidations(ctx context.Context, request *server.Request) (*server.Answer, error) {
	limit, err := pageSize(request.Query)
	if err != nil {
		return nil, err
	}
	wanted := revalidations.Filter{
		State: revalidations.State(request.Query.Get("state")), After: wire.ID(request.Query.Get("after")),
		Limit: limit,
	}
	return found(a.Revalidations.List(ctx, wire.ID(request.Query.Get("entry")), wanted))
}

// getRevalidation answers with one revalidation, and with what K08 can say about its cases.
func (a *Answers) getRevalidation(ctx context.Context, request *server.Request) (*server.Answer, error) {
	return found(a.Revalidations.Detail(ctx, wire.ID(request.Path["revalidation"])))
}
