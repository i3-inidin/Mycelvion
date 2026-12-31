// What K17 gets for a person who asks for their data (K02 LLD 3.7; operation exportPerson).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k02-identity/src/domain/personal"
)

// Exports knows the requests of people that K17 has sent; datarequests.Desk does.
type Exports interface {
	// Export returns a page of what there is about the person of a request, or the error that refuses it.
	Export(ctx context.Context, request *server.Request) (personal.Page, error)
}

// DataRequests returns the handler with which K17 gets the data of a person. Nobody is signed in behind
// the call.
func DataRequests(exports Exports) server.Handlers {
	return server.Handlers{
		"exportPerson": func(ctx context.Context, request *server.Request) (*server.Answer, error) {
			page, err := exports.Export(ctx, request)
			if err != nil {
				return nil, err
			}
			return server.JSON(http.StatusOK, page), nil
		},
	}
}
