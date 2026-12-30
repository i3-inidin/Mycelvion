// Command k21-reports: collects reports and findings, opens incidents and has their consequences carried out.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/access"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/brake"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/directory"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/intake"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/journal"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/postgres"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/api"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/config"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/domain/desk"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k21", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit. An operation without a handler answers that it is not built yet. A unit
// whose configuration cannot work does not start.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	chosen, err := config.Read(base.Settings)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Report)
	if err != nil {
		return nil, err
	}
	database, err := postgres.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	changes := journal.New(database, kernel.Evidence(), bus, postgres.Notes{}, base.Log)
	changes.Attach(base)
	records := postgres.New(database, base.Catalogue, changes)
	records.Enforce(base, chosen.Rules)
	taking := desk.NewIntake(records, directory.New(kernel, base.Settings), desk.Times{
		Grouping: chosen.Grouping, Block: chosen.Revalidation, Deadlines: chosen.Deadlines,
	})
	records.Work(base, desk.NewDuties(taking, brake.New(kernel, base.Settings)), desk.All...)
	if err := intake.Follow(bus, taking); err != nil {
		return nil, err
	}
	answers := api.New(desk.New(access.New(kernel.Decisions()), records, taking), taking, records)
	return base.Serve(kernel.Guarded(kernel.Halts(false),
		server.Provided{Contract: api.Incidents, Handlers: answers.Handlers()},
	))
}
