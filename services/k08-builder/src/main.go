// Command k08-builder is K08: people build agents with it, and it tests them before they become a version in
// the registry (K08 LLD).
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/access"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/api"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/drafts"
	"github.com/i3-inidin/Mycelvion/services/k08-builder/src/domain/entries"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k08", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit. An operation without a handler answers that it is not built yet. K08 does not check
// halts: what a test does goes through K06, which stops with every other work of agents.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	if _, err := events.Connect(base, api.Events); err != nil {
		return nil, err
	}
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	records := postgres.New(database, base.Catalogue)
	agents := registry.New(kernel.Client(registry.Provider(base.Settings.Address("K04_ADDRESS"))))
	gate := entries.NewGate(agents, access.New(kernel.Decisions()))
	return base.Serve(kernel.Guarded(nil, server.Provided{
		Contract: api.Builder, Handlers: api.New(drafts.NewDrafts(gate, agents, records), records).Handlers(),
	}))
}
