// Command k10-gateway: sends every model call to a model that is allowed for its data class, within the budget.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/api"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k10", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit. An operation without a handler answers that it is not built yet.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	settings := kernel.Guarded(kernel.Halts(false))
	decisions, chain := kernel.Decisions(), kernel.Evidence()
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	changes := journal.New(database, chain, bus, base.Log)
	changes.Attach(base)
	entries := postgres.NewCatalogue(database, api.Catalogue, changes)
	settings.Provided = []server.Provided{{
		Contract: api.Model, Handlers: api.Administration(entries, decisions),
	}}
	return base.Serve(settings)
}
