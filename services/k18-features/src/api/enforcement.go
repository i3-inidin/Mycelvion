// The operation with which components read the state of the features they enforce (K18 LLD part 2, 4.4).

package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

// maxAge is the number of seconds after which an answer counts as unknown, and so as off.
const maxAge = 60

// States is where the state is read.
type States interface {
	// States returns the state of some features in every area where somebody has switched them.
	States(ctx context.Context, features []string) (switches.Snapshot, error)
}

// enforcement answers the components.
type enforcement struct {
	catalogue *switches.Catalogue
	states    States
	current   func() error
}

// Enforcement returns the handler for components. Current returns an error as long as the stored state
// may differ from the evidence chain; nobody gets it then.
func Enforcement(catalogue *switches.Catalogue, states States, current func() error) server.Handlers {
	made := &enforcement{catalogue, states, current}
	return server.Handlers{"getFeatureState": made.state}
}

// state returns the state of the features that the calling component enforces.
func (e *enforcement) state(ctx context.Context, request *server.Request) (*server.Answer, error) {
	component, _, _ := strings.Cut(request.Call.Caller, "-")
	if asked := request.Query.Get("component"); asked != component {
		return nil, Catalogue.New("forbidden.denied",
			problem.WithCause(fmt.Errorf("%s asks for the features of %s", request.Call.Caller, asked)))
	}
	if err := e.current(); err != nil {
		return nil, Catalogue.New("halted.provider", problem.WithCause(err))
	}
	found, err := e.states.States(ctx, e.catalogue.EnforcedBy(component))
	if err != nil {
		return nil, err
	}
	return server.JSON(http.StatusOK, struct {
		CatalogueVersion string            `json:"catalogue_version"`
		StateVersion     int64             `json:"state_version"`
		MaxAge           int               `json:"max_age_seconds"`
		States           []switches.Switch `json:"states"`
	}{e.catalogue.Version, found.Version, maxAge, found.Switches}), nil
}
