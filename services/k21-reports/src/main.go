// Command k21-reports: collects reports and findings, opens incidents and has their consequences carried out.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-privacy"
	"github.com/i3-inidin/Mycelvion/libs/go-problem"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/access"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/brake"
	"github.com/i3-inidin/Mycelvion/services/k21-reports/src/adapters/datarequests"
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

// build connects the unit. A unit whose configuration cannot work does not start.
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
		Grouping: chosen.Grouping, Block: chosen.Revalidation, Renewal: chosen.RenewAdmission,
		Deadlines: chosen.Deadlines,
	})
	records.Work(base, desk.NewDuties(taking, brake.New(kernel, base.Settings)), desk.All...)
	if err := intake.Follow(bus, taking); err != nil {
		return nil, err
	}
	requests, err := datarequests.Follow(base, privacy.Parts{
		Calls:    kernel.Client(privacy.Provider(base.Settings.Address("K17_ADDRESS"))),
		Database: database, Bus: bus, Own: api.Incidents,
	}, postgres.People{}, changes)
	if err != nil {
		return nil, err
	}
	// K21 checks no halts itself (K21 LLD 5): people report what they see also while others are stopped.
	settings := kernel.Guarded(nil)
	work := desk.New(access.New(kernel.Decisions()), records, taking)
	settings.Provided = []server.Provided{{
		Contract: api.Incidents, Handlers: api.New(work, taking, records, requests, current(settings)).Handlers(),
	}}
	return base.Serve(settings)
}

// current returns a check whether the unit has a list of what K02 has cut off that still counts.
func current(settings server.Settings) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		if _, err := settings.Verifier.Cutoffs.RevokedBefore(ctx, "component", "k21"); err != nil {
			return api.Catalogue.New("halted.provider", problem.WithCause(err))
		}
		return nil
	}
}
