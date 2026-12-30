// Command k09-ingest: takes in originals, stores them encrypted and has them processed for the search.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/deletion"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/journal"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/originals"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/adapters/people"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/api"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/config"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/ingest"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k09-ingest", Version: version, Catalogue: api.Catalogue, Build: build}
}

// build connects the unit.
func build(ctx context.Context, base *unit.Base) (unit.Handler, error) {
	chosen := config.Read(base.Settings)
	kernel, err := trust.Connect(base)
	if err != nil {
		return nil, err
	}
	bus, err := events.Connect(base, api.Events)
	if err != nil {
		return nil, err
	}
	directory, chain := kernel.Client(tokens.Provider(base.Settings.Address("K02_ADDRESS"))), kernel.Evidence()
	service := &ingest.Service{
		Originals: originals.NewKeeper(kernel.Keys(false), originals.Open(base), api.Catalogue),
		Chain:     chain, Classes: kernel.Catalogues(), People: people.New(directory, api.Catalogue),
		Problems: api.Catalogue, Log: base.Log, Backlog: chosen.Backlog,
	}
	settings := kernel.Guarded(kernel.Halts(false))
	database, err := records.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	told := journal.Attach(base, database, bus)
	service.Records, service.Journal = database, told
	service.Deletions = &deletion.Service{Records: database, Chain: chain, Journal: told}
	settings.BodyLimit, settings.InFlight = chosen.BodyLimit, chosen.InFlight
	settings.Provided = []server.Provided{
		{Contract: api.Ingest, Handlers: api.Deliveries(service, database.Once)},
	}
	return base.Serve(settings)
}
