// Command k11-adapter-rest: carries decided actions to tools with a REST interface and holds their credentials.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-secrets"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/adapters/guardians"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/api"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/domain/actions"
)

const (
	workload = "k11-adapter-rest"
	// bodyLimit is enough for the largest request that a guardian takes, with its proofs. The domain refuses a
	// larger one with a reason of its own.
	bodyLimit = 4 << 20
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: workload, Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit. Only the gateway calls it, with its certificate, so it takes no access tokens.
func build(_ context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, nil)
	if err != nil {
		return nil, err
	}
	credentials, err := secrets.Connect(base, bus)
	if err != nil {
		return nil, err
	}
	halts := kernel.Halts(true)
	carrier := &actions.Carrier{
		Guardians:   guardians.New(base.Identity, base.Catalogue),
		Credentials: credentials,
		Catalogue:   base.Catalogue,
		Log:         base.Log,
		Owner:       workload,
	}
	return base.Serve(server.Settings{
		Provided:  []server.Provided{{Contract: api.Tool, Handlers: api.Actions(carrier, halts)}},
		Gate:      halts,
		Recorder:  kernel.Evidence(),
		BodyLimit: bodyLimit,
	})
}
