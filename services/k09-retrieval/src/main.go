// Command k09-retrieval: finds passages, originals and availability; every hit has its own decision.
package main

import (
	"context"
	"os"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/journal"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/api"
	"github.com/i3-inidin/Mycelvion/services/k09-retrieval/src/domain/administration"
)

// version is set when the image is built.
var version = "development"

func main() {
	os.Exit(unit.Main(component(), os.Args[1:]))
}

// component describes the unit.
func component() unit.Component {
	return unit.Component{Workload: "k09", Version: version, Catalogue: api.Catalogue, Build: build}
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
	service := &administration.Service{
		Chain: kernel.Evidence(), Classes: kernel.Catalogues(), Problems: api.Catalogue,
	}
	decisions, settings := kernel.Decisions(), kernel.Guarded(kernel.Halts(false))
	database, err := records.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	service.Records, service.Journal = database, journal.Attach(base, database, bus)
	settings.Provided = []server.Provided{
		{Contract: api.Retrieval, Handlers: api.Administration(database, decisions, service)},
		{Contract: api.Availability},
	}
	return base.Serve(settings)
}
