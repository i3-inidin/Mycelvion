// Command k04-registry is K04: it keeps what may run on the platform, with its versions and with its
// admissions per area (K04 LLD).
package main

import (
	"context"
	"errors"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/access"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/incidents"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/adapters/testruns"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/api"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/config"
	"github.com/i3-inidin/Mycelvion/services/k04-registry/src/domain/registry"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k04", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit. An operation without a handler answers that it is not built yet. K04 does not
// check halts: K03, the crossings and the runtimes do (K14 LLD 3.1).
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	kinds, err := config.Kinds(base.Settings)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	changes := journal.New(database, kernel.Evidence(), bus, base.Log)
	changes.Attach(base)
	records := postgres.New(database, base.Catalogue, changes)
	if err := attach(base, bus, records); err != nil {
		return nil, err
	}
	tests := testruns.New(kernel.Client(testruns.Provider(base.Settings.Address("K08_ADDRESS"))))
	rules := registry.New(access.New(kernel.Decisions(), kernel.Catalogues()), tests, records, kinds)
	settings := kernel.Guarded(nil)
	settings.Provided = []server.Provided{{
		Contract: api.Registry, Handlers: api.New(rules, records, current(settings)).Handlers(),
	}}
	return base.Serve(settings)
}

// attach starts what the unit does without a request: it ends admissions whose time is over, and does what
// incidents and the tests after them ask for.
func attach(base *unit.Base, bus *events.Bus, records *postgres.Registry) error {
	expiry := registry.NewExpiry(records, records, base.Log)
	base.Health.AddNotice("admissions whose time is over", expiry.Waiting)
	base.Go("admissions whose time is over", expiry.Run)
	blocks := registry.NewIncidents(records, base.Log)
	return errors.Join(incidents.Follow(bus, blocks.Block), testruns.Follow(bus, blocks.Reported))
}

// current returns a check whether the unit has a list of what K02 has cut off that still counts.
func current(settings server.Settings) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		if _, err := settings.Verifier.Cutoffs.RevokedBefore(ctx, "component", "k04"); err != nil {
			return api.Catalogue.New("halted.provider", problem.WithCause(err))
		}
		return nil
	}
}
