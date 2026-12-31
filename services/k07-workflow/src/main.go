// Command k07-workflow: runs admitted workflows with their steps, tasks for people and hooks.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/adapters/access"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/adapters/engine"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/api"
	"github.com/i3-inidin/Mycelvion/services/k07-workflow/src/domain/library"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k07", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit. An operation without a handler answers that it is not built yet.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	if _, err := events.Connect(base, api.Events); err != nil {
		return nil, err
	}
	// Nothing asks the engine for anything yet, because there are no runs.
	if _, err := engine.Connect(ctx, base); err != nil {
		return nil, err
	}
	definitions := library.New(
		registry.New(kernel.Client(registry.Provider(base.Settings.Address("K04_ADDRESS")))),
		access.New(kernel.Decisions()), kernel.Catalogues(), base.Log,
	)
	return base.Serve(kernel.Guarded(kernel.Halts(false),
		server.Provided{Contract: api.Workflow, Handlers: api.New(definitions).Handlers()},
	))
}
