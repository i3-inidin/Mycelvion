// Command k18-features: keeps the switches of the features whose use may be legally restricted, per area.
package main

import (
	"context"
	"maps"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/adapters/comparison"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/adapters/sealing"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/api"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/config"
	"github.com/i3-inidin/Mycelvion/services/k18-features/src/domain/switches"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(switches.Shipped), os.Args[1:]))
}

// component describes the unit. The catalogue is that of the release.
func component(catalogue func() (*switches.Catalogue, error)) unit.Component {
	return unit.Component{
		Workload: "k18-features", Version: version, Catalogue: api.Catalogue,
		Build: func(ctx context.Context, base *unit.Base) (unit.Handler, error) {
			release, err := catalogue()
			if err != nil {
				return nil, err
			}
			return build(ctx, base, release)
		},
	}
}

// build connects the unit. An operation without a handler answers that it is not built yet.
func build(ctx context.Context, base *unit.Base, release *switches.Catalogue) (unit.Handler, error) {
	chosen := config.Read(base.Settings)
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	settings := kernel.Guarded(kernel.Halts(false))
	chain, written, decisions := kernel.Evidence(), kernel.Written(), kernel.Decisions()
	sealed := sealing.New(kernel.Keys(false))
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	changes := journal.New(database, chain, written, bus, base.Log)
	changes.Attach(base)
	stored := postgres.New(database, changes)
	board := switches.New(release, stored, changes)
	compared := comparison.New(board, chosen.Comparison, base.Log)
	compared.Attach(base)
	handlers := api.Enforcement(release, stored, compared.Current)
	people := switches.NewAdministration(board, stored, sealed, api.Catalogue, chosen.SecondPerson)
	maps.Copy(handlers, api.Administration(release, people, decisions, compared.Current))
	settings.Provided = []server.Provided{{
		Contract: api.Features, Handlers: handlers,
		// A halt switches nothing off, so components go on reading the state (K18 LLD part 2, 4.4).
		DuringHalt: []string{"getFeatureState"},
	}}
	return base.Serve(settings)
}
