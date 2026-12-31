// The entrance of a unit, where other components come in. It is open as soon as the unit has its
// certificate. From then on the unit says how it is (contract k18.unit-health.v1, K18 LLD 5.6); everything
// else is the affair of its component, once that is there.

package unit

import (
	"context"
	"crypto/tls"
	_ "embed"
	"net/http"
	"sync/atomic"

	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-identity"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
)

// starting is the reason for every other answer until the component is there.
const starting = "unavailable.starting"

//go:embed generated/k18.unit-health.v1.json
var healthContract []byte

// HealthContract is the interface that every unit has, whatever its component provides. The answer of its
// operation getUnitHealth is a State.
var HealthContract = contract.MustLoad(healthContract)

// entrance answers the requests of other components.
type entrance struct {
	// frame has the operation of every unit. It needs neither the evidence chain nor a halt state, because
	// people want to know how a unit is just when these are missing.
	frame     http.Handler
	component atomic.Pointer[Handler]
}

// newEntrance returns an entrance that leads to no component yet.
func (b *Base) newEntrance() (*entrance, error) {
	health := b.Health
	answer := func(context.Context, *server.Request) (*server.Answer, error) {
		return server.JSON(http.StatusOK, health.Report().State), nil
	}
	frame, err := b.Serve(server.Settings{
		Provided: []server.Provided{{Contract: HealthContract, Handlers: server.Handlers{"getUnitHealth": answer}}},
		Unknown:  starting,
	})
	return &entrance{frame: frame}, err
}

// open lets requests through to the component.
func (e *entrance) open(component Handler) { e.component.Store(&component) }

// ServeHTTP implements http.Handler.
func (e *entrance) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	component := e.component.Load()
	if _, _, found := HealthContract.Match(r.Method, r.URL.EscapedPath()); found || component == nil {
		e.frame.ServeHTTP(w, r)
		return
	}
	(*component).ServeHTTP(w, r)
}

// tlsSettings returns the TLS of the entrance. Everybody needs a certificate until the component is there
// and says whether it has something for callers without one.
func (e *entrance) tlsSettings(own *identity.Identity) *tls.Config {
	settings, open := own.ServerTLS(true), own.ServerTLS(false)
	strict := settings.VerifyConnection
	settings.VerifyConnection = func(state tls.ConnectionState) error {
		if component := e.component.Load(); component != nil && (*component).AllowsAnonymous() {
			return open.VerifyConnection(state)
		}
		return strict(state)
	}
	return settings
}
