// Command k11-adapter-rest: carries decided actions to tools with a REST interface and holds their credentials.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k11-adapter-rest/src/api"
)

const workload = "k11-adapter-rest"

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: workload, Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit. Only the gateway calls it, with its certificate, so it takes no access tokens. An
// operation without a handler answers that it is not built yet.
func build(_ context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	return base.Serve(server.Settings{
		Provided: []server.Provided{{Contract: api.Tool}},
		Gate:     kernel.Halts(true),
		Recorder: kernel.Evidence(),
	})
}
