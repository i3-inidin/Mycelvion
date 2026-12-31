// What K17 hands to a person who asks for their data (K21 LLD 2.5).

package api

import (
	"context"
	"net/http"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/personal"
)

// Requests knows the requests of people that K17 has sent; datarequests.Requests does.
type Requests interface {
	// Export returns a page of what names the person of a request, or the error that refuses it.
	Export(ctx context.Context, request *server.Request) (personal.Page, error)
}

// exportIncidents hands K17 what names the person of a request. Nobody is signed in behind the call.
func (a *Answers) exportIncidents(ctx context.Context, request *server.Request) (*server.Answer, error) {
	if err := a.current(ctx); err != nil {
		return nil, err
	}
	page, err := a.requests.Export(ctx, request)
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, page), nil
}
