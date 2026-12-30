// Command k09-ingest: takes in originals, stores them encrypted and has them processed for the search.
package main

import (
	"context"
	"os"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-events"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/deletion"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/embedding"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/fulltext"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/journal"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/originals"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/records"
	"github.com/i3-inidin/Mycelvion/libs/go-knowledge/vectors"
	"github.com/i3-inidin/Mycelvion/libs/go-service/server"
	"github.com/i3-inidin/Mycelvion/libs/go-service/telemetry"
	"github.com/i3-inidin/Mycelvion/libs/go-service/unit"
	"github.com/i3-inidin/Mycelvion/libs/go-trust"
	"github.com/i3-inidin/Mycelvion/libs/go-trust/tokens"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/adapters/extraction"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/adapters/people"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/api"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/config"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/derivation"
	"github.com/i3-inidin/Mycelvion/services/k09-ingest/src/domain/ingest"
)

// settling lies between two looks at whether the unit is ready.
const settling = 100 * time.Millisecond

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
	keeper := originals.NewKeeper(kernel.Keys(false), originals.Open(base), api.Catalogue)
	service := &ingest.Service{
		Originals: keeper, Chain: chain, Classes: kernel.Catalogues(), People: people.New(directory, api.Catalogue),
		Problems: api.Catalogue, Log: base.Log, Backlog: chosen.Backlog,
	}
	halts := kernel.Halts(false)
	settings := kernel.Guarded(halts)
	database, err := records.Open(ctx, base)
	if err != nil {
		return nil, err
	}
	told := journal.Attach(base, database, bus)
	service.Records, service.Journal = database, told
	service.Deletions = &deletion.Service{Records: database, Chain: chain, Journal: told}
	if chosen.Workers > 0 {
		gateway := kernel.Client(embedding.Provider(base.Settings.Address("K10_ADDRESS")))
		work(base, chosen.Workers, &derivation.Service{
			Records: database, Originals: keeper, Texts: extraction.Open(base), Index: fulltext.Open(base),
			Vectors: vectors.Open(base), Models: embedding.New(gateway, api.Catalogue), Classes: kernel.Catalogues(),
			Chain: chain, Gate: halts, Problems: api.Catalogue, Log: base.Log,
		})
	}
	settings.BodyLimit, settings.InFlight = chosen.BodyLimit, chosen.InFlight
	settings.Provided = []server.Provided{
		{Contract: api.Ingest, Handlers: api.Deliveries(service, database.Once)},
	}
	return base.Serve(settings)
}

// work starts the workers of the derivation, as many for each kind of work, and the count of what they have
// left.
func work(base *unit.Base, workers int, service *derivation.Service) {
	service.Waiting = base.Telemetry.Gauge("work.waiting", "{job}", telemetry.Kind)
	service.GivenUp = base.Telemetry.Gauge("work.given_up", "{job}", telemetry.Kind)
	base.Go("count of the work", service.Count)
	for _, kind := range knowledge.Works {
		for range workers {
			base.Go("derivation, "+string(kind), func(ctx context.Context) error {
				begin(ctx, base)
				return service.Work(ctx, kind)
			})
		}
	}
}

// begin waits until the unit is ready for the first time. Before that the workers do not know the halt state
// yet, and every one of them would report that its work waits.
func begin(ctx context.Context, base *unit.Base) {
	for !base.Health.Report().Ready {
		select {
		case <-ctx.Done():
			return
		case <-time.After(settling):
		}
	}
}
