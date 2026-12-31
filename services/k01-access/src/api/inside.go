// What the other components find at the inner door (K01 LLD part 4, 1).

package api

import (
	"context"
	"maps"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k01-access/src/domain/personal"
)

// Requests knows the requests of people that K17 has sent; datarequests.Requests does.
type Requests interface {
	// Export returns a page of what K01 has about the person of a request, or the error that refuses it.
	Export(ctx context.Context, request *server.Request) (personal.Page, error)
}

// Inside returns the contracts of the inner door. An operation without a handler answers that it is not
// built yet.
func Inside(requests Requests, messages Messages) []server.Provided {
	handlers := server.Handlers{"exportRecords": exported(requests)}
	maps.Copy(handlers, senders(messages))
	return []server.Provided{{Contract: API}, {Contract: Internal, Handlers: handlers}}
}

// exported returns the handler that hands K17 what K01 has about the person of a request. Nobody is signed
// in behind the call.
func exported(requests Requests) server.Handler {
	return func(ctx context.Context, request *server.Request) (*server.Answer, error) {
		page, err := requests.Export(ctx, request)
		if err != nil {
			return nil, err
		}
		return server.JSON(http.StatusOK, page), nil
	}
}
