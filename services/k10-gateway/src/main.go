// Command k10-gateway: sends every model call to a model that is allowed for its data class, within the budget.
package main

import (
	"context"
	"maps"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/decision"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/access"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/identity"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/adapters/registry"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/api"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/config"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/health"
	"github.com/i3-inidin/Mycelvion/services/k10-gateway/src/domain/routing"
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
	chosen := config.Read(base.Settings)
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
	router, err := connectRouter(kernel, chosen, decisions, bus)
	if err != nil {
		return nil, err
	}
	handlers := api.Administration(entries, decisions)
	maps.Copy(handlers, api.Models(entries, router))
	settings.Provided = []server.Provided{{Contract: api.Model, Handlers: handlers}}
	return base.Serve(settings)
}

// connectRouter connects the choice of models with those who have a say in it: K02, K03 and K04.
func connectRouter(
	kernel *trust.Kernel, chosen config.Config, decisions *decision.Client, bus *events.Bus,
) (*routing.Router, error) {
	admissions := registry.NewAdmissions(kernel.Client(registry.Provider(chosen.RegistryAddress)), api.Catalogue)
	if err := admissions.Watch(bus); err != nil {
		return nil, err
	}
	return &routing.Router{
		Admissions: admissions, Rights: access.Models{Decisions: decisions},
		People: identity.NewPeople(kernel.Client(identity.Provider(chosen.FactsAddress)), api.Catalogue),
		Health: health.NewProviders(),
	}, nil
}
